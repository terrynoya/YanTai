<script setup lang="ts">
import { Handle, Position } from '@vue-flow/core'

defineProps<{
  data: { name: string; role?: string; kindLabel?: string }
  selected?: boolean
}>()
</script>

<template>
  <div class="event-node" :class="{ selected }">
    <Handle type="target" :position="Position.Left" />
    <div class="meta">
      <strong>{{ data.name }}</strong>
      <span>{{ data.role || data.kindLabel || '事件' }}</span>
    </div>
    <Handle type="source" :position="Position.Right" />
  </div>
</template>
