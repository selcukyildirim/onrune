import {defineConfig} from 'astro/config'
import starlight from '@astrojs/starlight'
export default defineConfig({
 site: 'https://selcukyildirim.github.io',
 base: '/onrune',
 integrations:[starlight({title:'Onrune',sidebar:[{label:'Overview',slug:'index'},{label:'Self-hosting',slug:'self-hosting'}]})],
})
