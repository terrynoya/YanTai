import { onMounted, onUnmounted, ref, watch } from 'vue'

const STORAGE_KEY = 'ne.readAloud'

type Prefs = { rate: number; continuous: boolean; voiceURI: string }

function loadPrefs(): Prefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return { rate: 1, continuous: true, voiceURI: '' }
    const v = JSON.parse(raw) as Prefs
    const rate = Number(v.rate)
    return {
      rate: Number.isFinite(rate) ? Math.min(1.4, Math.max(0.8, rate)) : 1,
      continuous: v.continuous !== false,
      voiceURI: typeof v.voiceURI === 'string' ? v.voiceURI : '',
    }
  } catch {
    return { rate: 1, continuous: true, voiceURI: '' }
  }
}

export function pickZhVoice(voices: SpeechSynthesisVoice[], uri?: string) {
  if (uri) {
    const hit = voices.find((v) => v.voiceURI === uri)
    if (hit) return hit
  }
  return (
    voices.find((v) => /^zh(-|$)/i.test(v.lang) && v.default) ||
    voices.find((v) => /^zh(-|$)/i.test(v.lang)) ||
    voices.find((v) => /chinese|汉语|中文|普通话|粤语/i.test(`${v.name} ${v.lang}`)) ||
    voices.find((v) => v.default) ||
    voices[0] ||
    null
  )
}

export function useReadAloud() {
  const prefs = loadPrefs()
  const speaking = ref(false)
  const paused = ref(false)
  const rate = ref(prefs.rate)
  const continuous = ref(prefs.continuous)
  const voiceURI = ref(prefs.voiceURI)
  const voices = ref<SpeechSynthesisVoice[]>([])
  const sentenceIndex = ref(-1)
  const hasZh = ref(false)
  let gen = 0

  function persist() {
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ rate: rate.value, continuous: continuous.value, voiceURI: voiceURI.value }),
    )
  }

  function refreshVoices() {
    if (typeof speechSynthesis === 'undefined') return
    const list = speechSynthesis.getVoices()
    voices.value = list
    hasZh.value = list.some(
      (v) => /^zh(-|$)/i.test(v.lang) || /chinese|汉语|中文|普通话/i.test(`${v.name} ${v.lang}`),
    )
    if (!voiceURI.value) {
      const zh = pickZhVoice(list)
      if (zh) voiceURI.value = zh.voiceURI
    }
  }

  watch([rate, continuous, voiceURI], persist)

  function stop() {
    gen += 1
    sentenceIndex.value = -1
    speaking.value = false
    paused.value = false
    if (typeof speechSynthesis !== 'undefined') speechSynthesis.cancel()
  }

  function pause() {
    if (!speaking.value || typeof speechSynthesis === 'undefined') return
    speechSynthesis.pause()
    paused.value = true
  }

  function resume() {
    if (!speaking.value || typeof speechSynthesis === 'undefined') return
    speechSynthesis.resume()
    paused.value = false
  }

  function speakOne(text: string, my: number): Promise<'end' | 'cancel'> {
    return new Promise((resolve) => {
      if (typeof speechSynthesis === 'undefined') {
        resolve('cancel')
        return
      }
      const u = new SpeechSynthesisUtterance(text)
      u.rate = rate.value
      const voice = pickZhVoice(voices.value, voiceURI.value)
      if (voice) {
        u.voice = voice
        u.lang = voice.lang
      } else {
        u.lang = 'zh-CN'
      }
      u.onend = () => resolve(my === gen ? 'end' : 'cancel')
      u.onerror = () => resolve('cancel')
      speechSynthesis.speak(u)
    })
  }

  async function speakSentences(sentences: string[], onQueueEnd: () => Promise<string[] | null> | string[] | null) {
    if (typeof speechSynthesis === 'undefined') return
    stop()
    const my = gen
    speaking.value = true
    paused.value = false
    await new Promise((r) => window.setTimeout(r, 40))
    if (my !== gen) return
    let queue = sentences.filter((s) => s.replace(/\s/g, '').length)
    while (my === gen) {
      if (!queue.length) {
        const next = await onQueueEnd()
        if (my !== gen) return
        if (!next || !next.length) break
        queue = next.filter((s) => s.replace(/\s/g, '').length)
        if (!queue.length) break
      }
      for (let i = 0; i < queue.length; i++) {
        if (my !== gen) return
        sentenceIndex.value = i
        const result = await speakOne(queue[i], my)
        if (result !== 'end' || my !== gen) return
      }
      queue = []
      sentenceIndex.value = -1
      if (!continuous.value) break
    }
    if (my === gen) {
      speaking.value = false
      paused.value = false
      sentenceIndex.value = -1
    }
  }

  onMounted(() => {
    refreshVoices()
    if (typeof speechSynthesis !== 'undefined') {
      speechSynthesis.addEventListener('voiceschanged', refreshVoices)
    }
  })
  onUnmounted(() => {
    stop()
    if (typeof speechSynthesis !== 'undefined') {
      speechSynthesis.removeEventListener('voiceschanged', refreshVoices)
    }
  })

  return {
    speaking,
    paused,
    rate,
    continuous,
    voiceURI,
    voices,
    sentenceIndex,
    hasZh,
    speakSentences,
    pause,
    resume,
    stop,
    refreshVoices,
  }
}
