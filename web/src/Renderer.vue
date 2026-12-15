<script setup lang="ts">
import {ref,computed} from 'vue'
import type {Component} from './client'
const p=defineProps<{component:Component,busy:boolean}>()
const out=defineEmits<{answer:[field:string,value:unknown],advance:[],resume:[],approval:[accept:boolean]}>()
const value=ref(''), selected=ref<string[]>([])
const fields=['string','integer','boolean','select','multi-select']
const type=computed(()=>p.component.type)
function submit(){
 const f=p.component.field;if(!f)return
 const v=type.value==='integer'?Number(value.value):type.value==='boolean'?value.value==='true':type.value==='multi-select'?selected.value:value.value
 out('answer',f,v)
}
</script>
<template>
 <form v-if="fields.includes(type)" @submit.prevent="submit">
  <label>{{component.label}}
   <input v-if="type==='string'||type==='integer'" v-model="value" :type="type==='integer'?'number':'text'" required maxlength="16384">
   <select :aria-label="component.label" v-else-if="type==='boolean'" v-model="value" required><option value="" disabled>Choose</option><option value="true">Yes</option><option value="false">No</option></select>
   <select :aria-label="component.label" v-else-if="type==='select'" v-model="value" required><option value="" disabled>Choose</option><option v-for="o in component.options" :key="o">{{o}}</option></select>
   <select :aria-label="component.label" v-else v-model="selected" multiple required><option v-for="o in component.options" :key="o">{{o}}</option></select>
  </label><button :disabled="busy">Send</button>
 </form>
 <div v-else-if="type==='approval'"><p>Approve {{component.label}}?</p><dl v-if="component.summary"><template v-for="(value,key) in component.summary" :key="key"><dt>{{key}}</dt><dd>{{value}}</dd></template></dl><button :disabled="busy" @click="out('approval',true)">Approve</button> <button :disabled="busy" @click="out('approval',false)">Decline</button></div>
 <div v-else-if="type==='resume'"><p>{{component.label}}</p><button :disabled="busy" @click="out('resume')">Resume onboarding</button></div>
 <div v-else-if="type==='action'"><p>Next: {{component.label}}</p><button :disabled="busy" @click="out('advance')">Continue</button></div>
 <p v-else-if="['progress','preview','error'].includes(type)" :role="type==='error'?'alert':'status'">{{component.label}}</p>
 <p v-else role="alert">This component is not supported.</p>
</template>
