/**
 * Mount Onrune from a same-origin deployment. Tokens stay in memory; they
 * never appear in a URL, cookie, web storage, or cross-origin message.
 */
export function mountOnrune(container, { url = '/', token, title = 'Onrune onboarding', onAuthRequired }) {
 const target = new URL(url, location.href)
 if (target.origin !== location.origin || !['https:','http:'].includes(target.protocol)) {
  throw new Error('Onrune embed requires a same-origin reverse proxy')
 }
 target.hash = 'embed'
 const iframe = document.createElement('iframe')
 iframe.title = title
 iframe.src = target.href
 iframe.style.cssText = 'width:100%;min-height:650px;border:0'
 let credential = token
 let waiting = false
 let destroyed = false
 function deliver() {
  if (destroyed || !waiting || !credential || !iframe.contentWindow) return
  iframe.contentWindow.postMessage({type:'onrune:connect',token:credential}, target.origin)
  credential = undefined
  waiting = false
 }
 function receive(e) {
  if (e.origin !== target.origin || e.source !== iframe.contentWindow) return
  if (e.data?.type === 'onrune:ready') {
   waiting = true
   deliver()
  } else if (e.data?.type === 'onrune:auth-required') {
   waiting = true
   if (credential) deliver()
   else onAuthRequired?.()
  } else if (e.data?.type === 'onrune:auth-rejected') {
   waiting = true
   deliver()
  }
 }
 window.addEventListener('message',receive)
 container.append(iframe)
 return {
  setToken(next) {
   if (destroyed) return
   if (typeof next !== 'string' || !next.trim()) throw new TypeError('An access token is required')
   credential = next
   deliver()
  },
  destroy(){destroyed=true;credential=undefined;window.removeEventListener('message',receive);iframe.remove()}
 }
}
