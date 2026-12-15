/**
 * Mount Onrune from a same-origin deployment. Tokens stay in memory; they
 * never appear in a URL, cookie, web storage, or cross-origin message.
 */
export function mountOnrune(container, { url = '/', token, title = 'Onrune onboarding' }) {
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
 function receive(e) {
  if (e.origin !== target.origin || e.source !== iframe.contentWindow || e.data?.type !== 'onrune:ready' || !credential) return
  iframe.contentWindow.postMessage({type:'onrune:connect',token:credential}, target.origin)
  credential = undefined
  window.removeEventListener('message',receive)
 }
 window.addEventListener('message',receive)
 container.append(iframe)
 return { destroy(){credential=undefined;window.removeEventListener('message',receive);iframe.remove()} }
}
