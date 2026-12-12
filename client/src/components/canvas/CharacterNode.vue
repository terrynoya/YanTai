<script setup lang="ts">
import { computed } from 'vue'
import { Handle, Position } from '@vue-flow/core'

const props = defineProps<{
  data: { name: string; role: string; hint?: string }
  selected?: boolean
}>()

const portraitSrc = computed(() => {
  const h = props.data.hint || ''
  if (h.startsWith('http://') || h.startsWith('https://') || h.startsWith('data:')) return h
  return ''
})
</script>

<template>
  <div class="char-node" :class="{ selected }">
    <Handle type="target" :position="Position.Left" />
    <div class="portrait">
      <img v-if="portraitSrc" :src="portraitSrc" alt="" />
      <span v-else>{{ (data.name || '？').slice(0, 1) }}</span>
    </div>
    <div class="meta">
      <strong>{{ data.name }}</strong>
      <span>{{ data.role || '角色' }}</span>
    </div>
    <Handle type="source" :position="Position.Right" />
  </div>
</template>
