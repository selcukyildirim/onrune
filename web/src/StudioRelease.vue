<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {APIError,type Client} from './client'

type Head={revision:string,generation:number}
type ReleaseState=Head&{baseline:string,history:(Head&{actor:string,operation:string,at:string})[]}
const props=defineProps<{client:Client,project:string,draft:string}>()
const emit=defineEmits<{changed:[],expired:[]}>()
const release=ref<ReleaseState>(),busy=ref(false),target=ref(''),status=ref(''),error=ref('')
const confirm=ref<'publish'|'rollback'>()
const revisions=computed(()=>release.value?[...new Set([release.value.baseline,...release.value.history.map(e=>e.revision)])].filter(x=>x!==release.value?.revision):[])
const path=()=>'/studio/releases/'+encodeURIComponent(props.project)
watch([()=>props.draft,target],()=>confirm.value=undefined)
async function execute(task:()=>Promise<void>){
 if(busy.value)return
 busy.value=true;error.value=''
 try{await task()}
 catch(e){
  if(e instanceof APIError&&e.status===401)emit('expired')
  else error.value=e instanceof Error?e.message:'Unable to update release'
 }finally{busy.value=false}
}
async function load(){
 confirm.value=undefined
 release.value=await props.client.request<ReleaseState>(path())
 if(!revisions.value.includes(target.value))target.value=''
}
function refresh(){return execute(async()=>{status.value='';await load()})}
function activate(){return execute(async()=>{
 const op=confirm.value, h=release.value
 if(!op||!h)return
 confirm.value=undefined; status.value=''
 const detail=op==='publish'?{manifest:props.draft}:{revision:target.value}
 const result=await props.client.request<Head>(path(),{operation:op,generation:h.generation,...detail})
 if(result.generation===h.generation){status.value='This revision is already active.';return}
 status.value=op==='publish'?'Simulated release published. Existing sessions did not change.':'Rollback saved for new sessions only.'
 release.value=undefined
 emit('changed')
 await load()
})}
</script>

<template>
 <section aria-label="Studio releases">
  <h2>Simulated releases</h2>
  <p>Changes apply only to new sessions. This does not enable external integrations.</p>
  <button type="button" :disabled="busy" @click="refresh">Load release history</button>
  <template v-if="release">
   <p>Active revision <code>{{release.revision.slice(0,12)}}</code> · Release {{release.generation}}</p>
   <button type="button" :disabled="busy||!draft.trim()" @click="confirm='publish'">Publish draft</button>
   <label>Rollback revision <select v-model="target" :disabled="busy">
    <option value="">Choose revision</option>
    <option v-for="item in revisions" :key="item" :value="item">{{item.slice(0,12)}}</option>
   </select></label>
   <button type="button" :disabled="busy||!target" @click="confirm='rollback'">Roll back</button>
   <div v-if="confirm">
    <p>{{confirm==='publish'?'Publish this draft for new simulated sessions?':'Use the selected revision for new simulated sessions?'}}</p>
    <button type="button" :disabled="busy" @click="activate">Confirm {{confirm==='publish'?'publish':'rollback'}}</button>
    <button type="button" :disabled="busy" @click="confirm=undefined">Cancel</button>
   </div>
   <ol v-if="release.history.length" aria-label="Release history">
    <li v-for="event in release.history" :key="event.generation">{{event.generation}} · {{event.operation}} · {{event.revision.slice(0,12)}} · {{event.actor}}</li>
   </ol>
  </template>
  <p v-if="status" role="status">{{status}}</p><p v-if="error" role="alert">{{error}}</p>
 </section>
</template>
