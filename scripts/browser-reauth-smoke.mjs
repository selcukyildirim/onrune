// Run after building web/dist; use a browser against a disposable mock API.
import assert from 'node:assert/strict'
import {createServer} from 'node:http'
import {readFile} from 'node:fs/promises'
import {resolve,sep} from 'node:path'
import {createRequire} from 'node:module'
const require=createRequire(import.meta.url)
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright')
const root=resolve(new URL('../web/dist',import.meta.url).pathname)
const approval={id:'fixture',project:'default',goal:'ready',version:1,approval:'test-only',ui:[{type:'approval',label:'Protected fixture',summary:{Note:'Private summary'}}]}
const expired=new Set()
let posts=0
function json(res,status,body){res.writeHead(status,{'content-type':'application/json'}).end(JSON.stringify(body))}
const server=createServer(async(req,res)=>{
 const path=new URL(req.url,'http://127.0.0.1').pathname
 const token=req.headers.authorization?.slice(7)
 if(path.startsWith('/v1/')){
  if(path.endsWith('/approval')){posts++;if(token==='old')return json(res,401,{error:'unauthorized'})}
  if(!['old','fresh','embedded','other'].includes(token)||expired.has(token))return json(res,401,{error:'unauthorized'})
  if(path==='/v1/projects')return json(res,200,{default:{product:'Fixture',goals:['ready']}})
  if(path==='/v1/sessions')return json(res,200,approval)
  if(token==='other')return json(res,404,{error:'not found'})
  if(path.endsWith('/events'))return res.writeHead(200,{'content-type':'text/event-stream'}).end('event: session\ndata: '+JSON.stringify(approval)+'\n\n')
  if(path.endsWith('/approval'))return json(res,200,{...approval,version:2,ui:[{type:'progress',label:'Done'}]})
  return json(res,200,approval)
 }
 if(path==='/host')return res.writeHead(200,{'content-type':'text/html'}).end(`<div id="widget"></div><script type="module">
 import { mountOnrune } from '/onrune-sdk.js'
 window.authRequests=0
 window.widget=mountOnrune(document.querySelector('#widget'),{token:'embedded',onAuthRequired(){window.authRequests++}})
 </script>`)
 const file=resolve(root,'.'+(path==='/'?'/index.html':path))
 if(!file.startsWith(root+sep))return res.writeHead(404).end()
 const type=file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':'text/html'
 try{const body=await readFile(file);res.writeHead(200,{'content-type':type}).end(body)}catch{res.writeHead(404).end()}
})
await new Promise(r=>server.listen(0,'127.0.0.1',r))
let browser
try{
 browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH,args:['--no-sandbox']})
 const page=await browser.newPage({viewport:{width:390,height:844}})
 const origin='http://127.0.0.1:'+server.address().port
 const errors=[]
 page.on('pageerror',e=>errors.push(e.message))
 async function connect(token){
  await page.getByLabel('Session access token').fill(token)
  await page.getByRole('button',{name:'Connect',exact:true}).click()
 }
 await page.goto(origin)
 await connect('old')
 await page.getByRole('button',{name:'Start',exact:true}).click()
 await page.getByText('Private summary').waitFor()
 // The stream may notice the expired credential too, but it cannot retry a write.

 await page.getByRole('button',{name:'Approve',exact:true}).click()
 await page.getByText('Session access expired.').waitFor({timeout:7000})
 assert.equal(await page.getByText('Private summary').count(),0)
 const original=posts
 await connect('fresh')
 await page.getByText('Private summary').waitFor()
 assert.equal(posts,original,'reauthentication must not replay an approval')
 await page.getByRole('button',{name:'Approve',exact:true}).click()
 await page.getByText('Done',{exact:true}).first().waitFor()
 assert.equal(posts,original+1)
 await page.goto(origin+'/host')
 const frame=page.frameLocator('iframe')
 await frame.getByRole('button',{name:'Start',exact:true}).click()
 await frame.getByText('Private summary').waitFor()
 await page.evaluate(()=>window.postMessage({type:'onrune:auth-required'},location.origin))
 assert.equal(await page.evaluate(()=>window.authRequests),0)
 expired.add('embedded')
 await page.waitForFunction(()=>window.authRequests===1)
 await page.evaluate(()=>window.widget.setToken('invalid'))
 await frame.getByText('unauthorized',{exact:true}).waitFor()
 assert.equal(await page.evaluate(()=>window.authRequests),1)
 await page.evaluate(()=>window.widget.setToken('other'))
 await frame.getByText('The previous session is not available with this credential.').waitFor()
 assert.equal(await frame.getByText('Private summary').count(),0)
 assert.equal(posts,original+1)
 assert.deepEqual(errors,[])
 console.log('Mobile browser: reconnected and resumed without replay; iframe denied cross-identity resume.')
}finally{await browser?.close();server.close()}
