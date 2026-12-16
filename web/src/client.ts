import {parseEvent} from './events.mjs'
export type Component = {assist?:boolean,type:string,label?:string,field?:string,options?:string[],summary?:Record<string,unknown>}
export type Session = {id:string,project:string,goal:string,version:number,revision?:string,goals?:string[],simulation:boolean,approval?:string,ui:Component[]}
export type Proposal = {status:'candidate'|'no_suggestion',field:string,version:number,value:unknown}
export type Projects = Record<string,{product:string,goals:string[],simulation:boolean,revision?:string,can_release?:boolean}>
export class APIError extends Error {
 constructor(readonly status:number,message:string){super(message)}
}
export class Client {
 constructor(readonly token:string,readonly base=''){}
 private headers(){return {Authorization:'Bearer '+this.token}}
 async request<T>(path:string,body?:unknown,key=crypto.randomUUID()):Promise<T>{
  const r=await fetch(this.base+'/v1'+path,{method:body===undefined?'GET':'POST',headers:{...this.headers(),...(body===undefined?{}:{'Content-Type':'application/json','Idempotency-Key':key})},body:body===undefined?undefined:JSON.stringify(body),cache:'no-store'})
  if(!r.ok){
   const j=await r.json().catch(()=>null)
   throw new APIError(r.status,typeof j?.error==='string'?j.error:'Request failed')
  }
  return r.json()
 }
 async events(id:string,signal:AbortSignal,onState:(s:Session)=>void){
  const r=await fetch(this.base+'/v1/sessions/'+encodeURIComponent(id)+'/events',{headers:this.headers(),signal,cache:'no-store'})
  if(!r.ok||!r.body)throw new APIError(r.status,'Stream unavailable')
  const reader=r.body.getReader(),decoder=new TextDecoder()
  let buffer=''
  try{while(!signal.aborted){
   const {done,value}=await reader.read();if(done)break
   buffer+=decoder.decode(value,{stream:true})
   if(buffer.length>1_000_000)throw new Error('Oversized event')
   let end:number;while((end=buffer.indexOf('\n\n'))>=0){
    const item=parseEvent(buffer.slice(0,end));buffer=buffer.slice(end+2);if(item)onState(item as Session)
   }
  }}finally{reader.releaseLock()}
 }
}
