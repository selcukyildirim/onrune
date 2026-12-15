export function parseEvent(block) {
 const lines=block.split('\n')
 if(!lines.includes('event: session'))return null
 const raw=lines.filter(s=>s.startsWith('data:')).map(s=>s.slice(5).trimStart()).join('\n')
 if(!raw)return null
 const data=JSON.parse(raw)
 return data&&typeof data.id==='string'&&Number.isSafeInteger(data.version)&&Array.isArray(data.ui)?data:null
}
