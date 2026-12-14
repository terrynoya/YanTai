<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, type Work } from '../../api'
import { useWorkStore } from '../../stores/work'

const work = useWorkStore()
const err = ref('')
const saving = ref(false)
const saved = ref(false)

const title = ref('')
const genre = ref('')
const audience = ref('')
const language = ref('zh')
const pov = ref('')
const chapterCount = ref<number | ''>('')
const targetWords = ref<number | ''>('')
const wordsPerChapterOverride = ref<number | ''>('')
const wordsPerChapterLocked = ref(false)
const styleGuide = ref('')
const themeOneLiner = ref('')

function syncFromBundle() {
  const b = work.bundle
  if (!b) return
  title.value = b.title || ''
  genre.value = b.genre || ''
  audience.value = b.audience || ''
  language.value = b.language || 'zh'
  pov.value = b.pov || ''
  chapterCount.value = b.chapterCount || ''
  targetWords.value = b.targetWords || ''
  wordsPerChapterOverride.value = b.wordsPerChapterOverride || ''
  wordsPerChapterLocked.value = !!b.wordsPerChapterLocked
  styleGuide.value = b.styleGuide || ''
  themeOneLiner.value = b.themeOneLiner || ''
  saved.value = false
}

watch(() => work.bundle?.id, syncFromBundle, { immediate: true })
watch(
  () => [
    work.bundle?.genre,
    work.bundle?.chapterCount,
    work.bundle?.targetWords,
    work.bundle?.wordsPerChapterOverride,
    work.bundle?.wordsPerChapterLocked,
    work.bundle?.styleGuide,
  ],
  syncFromBundle,
)

const derivedWords = computed(() => {
  if (wordsPerChapterLocked.value) {
    const n = Number(wordsPerChapterOverride.value) || 0
    return n > 0 ? n : 0
  }
  const cc = Number(chapterCount.value) || 0
  const tw = Number(targetWords.value) || 0
  if (cc > 0 && tw > 0) {
    return Math.max(800, Math.round(tw / cc))
  }
  const ov = Number(wordsPerChapterOverride.value) || 0
  return ov > 0 ? ov : 0
})

const derivedHint = computed(() => {
  if (derivedWords.value > 0) {
    const locked = wordsPerChapterLocked.value ? '（已锁定）' : ''
    const cc = Number(chapterCount.value) || 0
    const tw = Number(targetWords.value) || 0
    if (!wordsPerChapterLocked.value && cc > 0 && tw > 0) {
      return `目标 ${tw.toLocaleString()} 字 ÷ ${cc} 章 ≈ 每章 ${derivedWords.value} 字${locked}`
    }
    return `建议每章约 ${derivedWords.value} 字${locked}`
  }
  return '未定调时，Agent 字数按指示或默认 1800'
})

const agentDefault = computed(() => {
  const n = derivedWords.value
  if (n <= 0) return 1800
  return Math.min(8000, Math.max(400, n))
})

async function save() {
  if (!work.bundle) return
  saving.value = true
  err.value = ''
  saved.value = false
  try {
    const body = {
      title: title.value.trim(),
      genre: genre.value.trim(),
      audience: audience.value.trim(),
      language: language.value.trim() || 'zh',
      pov: pov.value.trim(),
      chapterCount: Number(chapterCount.value) || 0,
      targetWords: Number(targetWords.value) || 0,
      wordsPerChapterOverride: Number(wordsPerChapterOverride.value) || 0,
      wordsPerChapterLocked: wordsPerChapterLocked.value,
      styleGuide: styleGuide.value.trim(),
      themeOneLiner: themeOneLiner.value.trim(),
    }
    const res = await api.put<{ work: Work; wordsPerChapter: number }>(
      `/api/v1/works/${work.bundle.id}`,
      body,
    )
    Object.assign(work.bundle, res.work, { wordsPerChapter: res.wordsPerChapter })
    saved.value = true
  } catch (e: any) {
    err.value = e.message || String(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="work-setup">
    <p class="hint">
      定调约束全书规模与文风；填章数与总字数后会算出建议每章字数，并作为 Agent 起草默认字数。
    </p>
    <p v-if="err" class="err">{{ err }}</p>

    <label class="setup-field">
      <span>作品标题</span>
      <input v-model="title" />
    </label>
    <label class="setup-field">
      <span>类型</span>
      <input v-model="genre" placeholder="都市、玄幻、悬疑…" />
    </label>
    <div class="setup-row">
      <label class="setup-field">
        <span>受众</span>
        <input v-model="audience" placeholder="可选" />
      </label>
      <label class="setup-field">
        <span>语言</span>
        <input v-model="language" placeholder="zh" />
      </label>
      <label class="setup-field">
        <span>人称</span>
        <select v-model="pov">
          <option value="">未定</option>
          <option value="第一人称">第一人称</option>
          <option value="第三人称限制">第三人称限制</option>
          <option value="第三人称全知">第三人称全知</option>
        </select>
      </label>
    </div>

    <div class="setup-row">
      <label class="setup-field">
        <span>计划总章数</span>
        <input v-model="chapterCount" type="number" min="0" placeholder="如 30" />
      </label>
      <label class="setup-field">
        <span>目标总字数</span>
        <input v-model="targetWords" type="number" min="0" placeholder="如 150000" />
      </label>
    </div>

    <div class="setup-derived">
      <strong>{{ derivedHint }}</strong>
      <p class="hint">Agent 起草默认约 {{ agentDefault }} 字（指示里写了字数则以指示为准）</p>
    </div>

    <label class="setup-check">
      <input v-model="wordsPerChapterLocked" type="checkbox" />
      锁定每章字数（改总字数/章数不再自动覆盖）
    </label>
    <label class="setup-field">
      <span>每章字数{{ wordsPerChapterLocked ? '（锁定）' : '（可选手改）' }}</span>
      <input
        v-model="wordsPerChapterOverride"
        type="number"
        min="0"
        :disabled="!wordsPerChapterLocked && Number(chapterCount) > 0 && Number(targetWords) > 0"
        placeholder="锁定后手改，或未填章数/总字数时直接指定"
      />
    </label>

    <label class="setup-field">
      <span>一句话卖点</span>
      <textarea v-model="themeOneLiner" rows="3" placeholder="可选：谁、在什么处境、要做什么、最大阻碍" />
    </label>
    <label class="setup-field">
      <span>叙事风格 / 文风</span>
      <textarea
        v-model="styleGuide"
        rows="5"
        placeholder="语气、节奏、禁区摘要，例如：冷静克制，少形容词；对话短；不写内心独白过长"
      />
    </label>

    <div class="form-row" style="margin-top: 12px">
      <button type="button" :disabled="saving" @click="save">保存定调</button>
      <span v-if="saved" class="hint">已保存</span>
    </div>
  </div>
</template>
