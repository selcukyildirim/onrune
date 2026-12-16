<script setup lang="ts">
import {ref,shallowRef,watch,onMounted,onUnmounted} from 'vue'
import {APIError,Client,type Projects,type Proposal,type Session} from './client'
import Renderer from './Renderer.vue'
import FieldAssist from './FieldAssist.vue'
import StudioRelease from './StudioRelease.vue'
const token=ref(''), projects=ref<Projects>({}), project=ref(''), goal=ref(''),resume=ref('')
const state=ref<Session>(),issue=ref(''), busy=ref(false), streamMessage=ref(''), entries=ref<string[]>([])
const proposal=ref<Proposal>(), sessionGoal=ref('')
watch(()=>state.value?.goal,g=>sessionGoal.value=g??'')
const studio=ref(false), manifest=ref(''), validation=ref(''), normalized=ref(''), openapi=ref(''), candidates=ref<{id:string,method:string,path:string}[]>([])
const client=shallowRef<Client>();let stream:AbortController|undefined
let resumeAfterAuth:string|undefined, pendingExpiry=false
const embedded=window.parent!==window&&location.hash==='#embed'
type Recovery={id:string,version:number,status:string,action?:string,operation_id?:string}
const recoveryID=ref(''),recoveryActor=ref(''),recovery=ref<Recovery>()
watch([recoveryID,recoveryActor],()=>recovery.value=undefined)
function inspectRecovery(){return job(async()=>{
 if(!client.value)return
 recovery.value=await client.value.request<Recovery>('/studio/sessions/'+encodeURIComponent(recoveryID.value.trim())+'/reconciliation?actor='+encodeURIComponent(recoveryActor.value.trim()))
})}
function verifyRecovery(){return job(async()=>{
 if(!client.value||!recovery.value||recovery.value.status!=='awaiting_verification')return
 const current=recovery.value
 recovery.value=await client.value.request<Recovery>('/studio/sessions/'+encodeURIComponent(current.id)+'/reconciliation',{actor:recoveryActor.value.trim(),version:current.version,operation_id:current.operation_id})
})}
const recoveryLabels:Record<string,string>={not_pending:'There is no unresolved operation.',not_recoverable:'This operation cannot be verified automatically.',executing:'The original request may still be running. Check again after a minute.',awaiting_verification:'Ready for a read-only provider check.',reconciled:'Verified and saved. No write was retried.'}

watch(project,p=>goal.value=projects.value[p]?.goals[0]??'')
function apply(s:Session){if(state.value?.id===s.id&&state.value.version>=s.version)return
 proposal.value=undefined;state.value=s;entries.value=[...entries.value,s.ui[0]?.label??'Session updated'].slice(-20)
}
function expire(){
 if(!client.value)return
 if(busy.value){pendingExpiry=true;return}
 pendingExpiry=false;stream?.abort();resumeAfterAuth=state.value?.id
 client.value=undefined;projects.value={};project.value='';goal.value='';resume.value=''
 proposal.value=undefined;state.value=undefined;entries.value=[]
 studio.value=false;manifest.value='';validation.value='';normalized.value='';openapi.value='';candidates.value=[]
 recoveryID.value='';recoveryActor.value='';recovery.value=undefined
 streamMessage.value='';issue.value='Session access expired. Connect with a fresh token.'
 if(embedded)window.parent.postMessage({type:'onrune:auth-required'},location.origin)
}
async function watchSession(id:string){
 stream?.abort();streamMessage.value='';const controller=new AbortController();stream=controller
 const active=client.value
 try{while(!controller.signal.aborted&&active&&active===client.value){
  await active.events(id,controller.signal,apply)
  if(!controller.signal.aborted)await new Promise(r=>setTimeout(r,300))
 }}catch(e){
  if(controller.signal.aborted||client.value!==active)return
  if(e instanceof APIError&&e.status===401)expire()
  else streamMessage.value='Live updates disconnected. Use Refresh.'
 }
}
async function job(task:()=>Promise<void>){
 if(busy.value)return
 busy.value=true;issue.value=''
 try{await task()}
 catch(e){
  if(client.value&&e instanceof APIError&&e.status===401)pendingExpiry=true
  else {
   issue.value=e instanceof Error?e.message:'Request failed'
   if(embedded&&!client.value)window.parent.postMessage({type:'onrune:auth-rejected'},location.origin)
  }
 }finally{busy.value=false;if(pendingExpiry)expire()}
}
function connect(){return job(async()=>{
 const next=new Client(token.value);token.value=''
 const list=await next.request<Projects>('/projects')
 let restored:Session|undefined
 if(resumeAfterAuth){
  try{restored=await next.request<Session>('/sessions/'+encodeURIComponent(resumeAfterAuth))}
  catch(e){
   if(!(e instanceof APIError)||e.status!==404)throw e
   issue.value='The previous session is not available with this credential.'
  }
 }
 resumeAfterAuth=undefined;stream?.abort()
 proposal.value=undefined;state.value=undefined;entries.value=[];client.value=next;projects.value=list
 project.value=restored?.project??Object.keys(list)[0]??'';goal.value=list[project.value]?.goals[0]??''
 if(restored){apply(restored);void watchSession(restored.id)}
})}
function reloadProjects(){return job(async()=>{
 if(!client.value)return
 projects.value=await client.value.request<Projects>('/projects')
 if(!projects.value[project.value])project.value=Object.keys(projects.value)[0]??''
 if(!projects.value[project.value]?.goals.includes(goal.value))goal.value=projects.value[project.value]?.goals[0]??''
})}
function open(existing=false){return job(async()=>{
 if(!client.value)return
 const s=existing?await client.value.request<Session>('/sessions/'+encodeURIComponent(resume.value.trim())):await client.value.request<Session>('/sessions',{project:project.value,goal:goal.value,revision:projects.value[project.value]?.revision})
 entries.value=[];state.value=undefined;apply(s);void watchSession(s.id)
})}
function action(op:string,data:Record<string,unknown>={}){return job(async()=>{
 if(!client.value||!state.value)return;const s=state.value
 apply(await client.value.request<Session>('/sessions/'+s.id+'/'+op,{version:s.version,...data}))
})}
function suggest(text:string){
 return job(async()=>{
  if(!client.value||!state.value)return
  const s=state.value, component=s.ui.find(c=>c.assist&&c.field)
  if(!component?.field)return
  proposal.value=undefined
  const r=await client.value.request<Proposal>('/sessions/'+s.id+'/suggest',{text,field:component.field,version:s.version,consent:true})
  if(state.value?.id===s.id&&state.value.version===r.version&&component.field===r.field)proposal.value=r
 })
}
function confirmSuggestion(){
 const p=proposal.value
 if(!p||p.status!=='candidate'||state.value?.version!==p.version||!state.value.ui.some(c=>c.field===p.field&&c.assist))return
 return action('message',{field:p.field,value:p.value})
}
function refresh(){return job(async()=>{if(client.value&&state.value){const id=state.value.id;apply(await client.value.request<Session>('/sessions/'+id));void watchSession(id)}})}
function check(){return job(async()=>{validation.value='';normalized.value='';if(client.value){const r=await client.value.request<{goals:string[],manifest:unknown}>('/studio/validate',{manifest:manifest.value});validation.value='Validated goals: '+r.goals.join(', ');normalized.value=JSON.stringify(r.manifest,null,2)}})}
function discover(){return job(async()=>{if(client.value){const r=await client.value.request<{candidates:typeof candidates.value}>('/studio/openapi',{document:openapi.value});candidates.value=r.candidates}})}
function exportDraft(){const a=document.createElement('a');const u=URL.createObjectURL(new Blob([normalized.value],{type:'application/json'}));a.href=u;a.download='onrune-manifest.json';a.click();setTimeout(()=>URL.revokeObjectURL(u),1000)}
function embed(e:MessageEvent){if(e.origin!==location.origin||e.source!==window.parent||e.data?.type!=='onrune:connect'||typeof e.data.token!=='string'||client.value||busy.value)return;token.value=e.data.token;void connect()}
onMounted(()=>{if(embedded){window.addEventListener('message',embed);window.parent.postMessage({type:'onrune:ready'},location.origin)}})
onUnmounted(()=>{stream?.abort();window.removeEventListener('message',embed)})
</script>
<template>
 <header><strong>Onrune</strong><span>Define goals, not screens.</span></header>
 <main>
  <h1>Onboarding workspace</h1>
  <form v-if="!client" @submit.prevent="connect"><label>Session access token<input v-model="token" type="password" required autocomplete="off"></label><button :disabled="busy">Connect</button></form>
  <template v-else>
   <section class="controls">
    <label for="on-project">Project</label><select id="on-project" v-model="project"><option v-for="(p,k) in projects" :key="k" :value="k">{{p.product}}</option></select>
    <label for="on-goal">Goal</label><select id="on-goal" v-model="goal"><option v-for="g in projects[project]?.goals" :key="g">{{g}}</option></select>
    <button :disabled="busy||!goal" @click="open()">Start</button>
    <button :disabled="busy" @click="reloadProjects">Reload projects</button>
   </section>
   <form class="controls" @submit.prevent="open(true)"><label>Session ID<input v-model="resume" required></label><button :disabled="busy">Resume</button><button v-if="state" type="button" :disabled="busy" @click="refresh">Refresh</button></form>
   <section v-if="state" aria-label="Conversation">
    <p v-if="state.simulation" class="badge">Simulation. No external product writes.</p>
    <details><summary>Session ID</summary><code>{{state.id}}</code><p v-if="state.revision">Revision <code>{{state.revision.slice(0,12)}}</code></p></details>
    <form v-if="state.goals?.length" @submit.prevent="action('goal',{goal:sessionGoal})">
     <label>Session goal <select v-model="sessionGoal"><option v-for="g in state.goals" :key="g">{{g}}</option></select></label>
     <button :disabled="busy||!sessionGoal||sessionGoal===state.goal">Change goal</button>
    </form>
    <ol aria-label="Activity" class="history"><li v-for="(line,i) in entries" :key="i">{{line}}</li></ol>
    <Renderer v-for="(c,i) in state.ui" :key="state.id+':'+state.version+':'+i" :component="c" :busy="busy" @answer="(field,value)=>action('message',{field,value})" @advance="action('advance')" @resume="action('resume')" @approval="accept=>action('approval',{accept,approval:state?.approval})"/>
    <FieldAssist v-if="state.ui.some(c=>c.assist&&c.field)" :key="state.id+':assist:'+state.version" :busy="busy" :proposal="proposal" @suggest="suggest" @confirm="confirmSuggestion" @dismiss="proposal=undefined"/>
   </section>
   <button @click="studio=!studio">{{studio?'Close Studio':'Open Studio'}}</button>
   <form v-if="studio" @submit.prevent="check"><h2>Agent Studio</h2><label>Manifest draft<textarea v-model="manifest" required rows="12"></textarea></label><button :disabled="busy">Validate</button><p role="status">{{validation}}</p><button v-if="normalized" type="button" @click="exportDraft">Export validated JSON</button><small> Validation does not publish your draft.</small></form>
   <form v-if="studio" @submit.prevent="discover"><label>OpenAPI draft<textarea v-model="openapi" required rows="8"></textarea></label><button :disabled="busy">List candidate operations</button><ul><li v-for="op in candidates" :key="op.id">{{op.method}} {{op.path}} · {{op.id}}</li></ul><small>Discovered operations stay disabled until an operator configures a binding.</small></form>
   <StudioRelease v-if="studio&&project&&projects[project]?.can_release" :key="project" :client="client" :project="project" :draft="manifest" @changed="reloadProjects" @expired="expire"/>
   <section v-if="studio">
    <h2>Verify an unresolved operation</h2>
    <p>For operators only. This checks the original provider receipt and never retries a write.</p>
    <form @submit.prevent="inspectRecovery"><label>Session ID for reconciliation<input v-model="recoveryID" :disabled="busy" required></label><label>Session actor<input v-model="recoveryActor" :disabled="busy" required></label><button :disabled="busy">Inspect session</button></form>
    <template v-if="recovery"><p role="status">{{recoveryLabels[recovery.status]??recovery.status}}</p><p v-if="recovery.action">Action: <code>{{recovery.action}}</code></p><button v-if="recovery.status==='awaiting_verification'" :disabled="busy" @click="verifyRecovery">Verify original operation</button></template>
   </section>
  </template>
  <p v-if="issue" role="alert">{{issue}}</p><p v-if="streamMessage" role="status">{{streamMessage}}</p>
 </main>
</template>
