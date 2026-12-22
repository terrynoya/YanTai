<script setup lang="ts">
import { computed } from 'vue'
import { countWords, formatCount } from '../../lib/wordCount'

const props = defineProps<{
  chapterBody: string
  bookBodies: string[]
  chapterTitle?: string
}>()

const chapterWords = computed(() => countWords(props.chapterBody))
const bookWords = computed(() => props.bookBodies.reduce((sum, body) => sum + countWords(body), 0))
</script>

<template>
  <footer class="body-stats" aria-label="正文字数">
    <span :title="chapterTitle || '当前章'">本章 {{ formatCount(chapterWords) }} 字</span>
    <span class="body-stats-sep">·</span>
    <span>全书 {{ formatCount(bookWords) }} 字</span>
    <span class="body-stats-note">不计空白</span>
  </footer>
</template>
