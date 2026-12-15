<script setup lang="ts">
import {computed,ref} from 'vue'
import type {Proposal} from './client'
const props=defineProps<{busy:boolean,proposal?:Proposal}>()
const emit=defineEmits<{suggest:[text:string],confirm:[],dismiss:[]}>()
const text=ref('')
const display=computed(()=>{
 const v=props.proposal?.value
 if(Array.isArray(v))return v.join(', ')
 return typeof v==='boolean'?(v?'Yes':'No'):String(v??'')
})
function suggest(){
 if(!text.value.trim())return
 emit('suggest',text.value)
}
</script>
<template>
 <details>
  <summary>Optional: describe the answer in your own words</summary>
  <form @submit.prevent="suggest">
   <label>Describe the current answer<textarea v-model="text" required maxlength="2048" rows="3" :disabled="busy"></textarea></label>
   <small>Your text and this field’s options go to the configured model. Do not include secrets.</small>
   <div><button :disabled="busy||!text.trim()">Ask model for a suggestion</button></div>
  </form>
  <p v-if="proposal?.status==='no_suggestion'" role="status">No supported suggestion. You can enter the answer directly.</p>
  <div v-else-if="proposal?.status==='candidate'">
   <p role="status">Suggested answer: <strong>{{display}}</strong></p>
   <button :disabled="busy" @click="emit('confirm')">Use this answer</button>
   <button :disabled="busy" @click="emit('dismiss')">Dismiss</button>
  </div>
 </details>
</template>
