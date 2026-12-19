<script setup lang="ts">
import { ref } from 'vue'
import { api } from '../../api'
import { useWorkStore } from '../../stores/work'
import type { Preview } from './relation'
const props = defineProps<{ candidate: Preview }>()
const emit = defineEmits<{ done: [id: string]; cancel: [] }>()
const work = useWorkStore(),
  workId = work.bundle!.id
const busy = ref(false),
  error = ref(''),
  saved = ref(false)
async function confirm() {
  if (busy.value || work.bundle?.id !== workId) return
  busy.value = true
  try {
    const { previewId, requestId } = props.candidate
    const r = await api.post<{ relationId: string }>(
      '/api/v1/works/' + workId + '/story-canvas/changes/commit',
      { previewId, requestId },
    )
    saved.value = true
    await work.refreshMetadata(workId)
    emit('done', r.relationId)
  } catch (e: any) {
    error.value = saved.value ? '已保存，刷新失败，请重新加载画布' : e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="proposal">
    <strong>{{ candidate.label }}</strong>
    <p v-if="candidate.operation" class="detail">
      {{ candidate.before }} {{ candidate.before ? ' → ' : '' }}{{ candidate.after }}
    </p>
    <h3 v-else>{{ candidate.before || '未记录' }} → {{ candidate.after }}</h3>
    <p v-if="candidate.note || !candidate.operation">缘由 · {{ candidate.note || '未填写' }}</p>
    <p v-if="candidate.evidence || !candidate.operation">依据 · {{ candidate.evidence }}</p>
    <p>{{ candidate.impact }}</p>
    <p role="alert" v-if="error">{{ error }}</p>
    <button :disabled="busy" @click="emit('cancel')">{{ saved ? '关闭' : '取消' }}</button>
    <button
      v-if="candidate.operation === 'split' && candidate.parts"
      :disabled="busy || saved"
      @click="work.canvasSplit = candidate"
    >
      调整边界 / 合并
    </button>
    <button class="save" :disabled="busy || saved" @click="confirm">
      {{ saved ? '已保存' : candidate.operation ? '确认保存' : '确认保存关系' }}
    </button>
  </section>
</template>
<style scoped>
.detail {
  white-space: pre-wrap;
}
.proposal {
  padding: 14px;
  border: 1px solid var(--line);
  background: var(--panel);
  overflow-wrap: anywhere;
  border-radius: 10px;
  color: var(--ink);
}
h3,
[role='alert'] {
  color: var(--seal);
}
button {
  padding: 6px 10px;
  cursor: pointer;
  border-radius: 6px;
  border: 1px solid var(--line);
}
.save {
  background: var(--seal);
  color: white;
  margin-left: 6px;
}
</style>
