import { onMounted, onUnmounted, ref, watch } from 'vue'
import { ApiError, api, fetchTtsSpeak, type TtsMeta, type TtsVoice } from '../api'

const STORAGE_KEY = 'ne.readAloud'

type Engine = 'edge' | 'browser'

type Prefs = {
  rate: number
  continuous: boolean
  engine: Engine
  voiceURI: string
  edgeVoice: string
}

function loadPrefs(): Prefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) {
      return { rate: 1, continuous: true, engine: 'edge', voiceURI: '', edgeVoice: 'zh-CN-XiaoxiaoNeural' }
    }
    const v = JSON.parse(raw) as Partial<Prefs>
    const rate = Number(v.rate)
    return {
      rate: Number.isFinite(rate) ? Math.min(1.4, Math.max(0.8, rate)) : 1,
      continuous: v.continuous !== false,
      engine: v.engine === 'browser' ? 'browser' : 'edge',
      voiceURI: typeof v.voiceURI === 'string' ? v.voiceURI : '',
      edgeVoice: typeof v.edgeVoice === 'string' && v.edgeVoice ? v.edgeVoice : 'zh-CN-XiaoxiaoNeural',
    }
  } catch {
    return { rate: 1, continuous: true, engine: 'edge', voiceURI: '', edgeVoice: 'zh-CN-XiaoxiaoNeural' }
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
  const engine = ref<Engine>(prefs.engine)
  const voiceURI = ref(prefs.voiceURI)
  const edgeVoice = ref(prefs.edgeVoice)
  const voices = ref<SpeechSynthesisVoice[]>([])
  const edgeVoices = ref<TtsVoice[]>([])
  const edgeAvailable = ref(false)
  const ttsHint = ref('')
  const sentenceIndex = ref(-1)
  const hasZh = ref(false)
  let gen = 0
  let audio: HTMLAudioElement | null = null
  let audioUrl: string | null = null
  let abort: AbortController | null = null
  let unlockAudio: HTMLAudioElement | null = null

  function unlockPlayback() {
    if (!unlockAudio) unlockAudio = new Audio()
    unlockAudio.muted = true
    void unlockAudio.play().then(() => {
      unlockAudio?.pause()
      if (unlockAudio) unlockAudio.muted = false
    })
  }

  function endAloudSession() {
    speaking.value = false
    paused.value = false
    sentenceIndex.value = -1
    clearAudio()
  }

  function failAloud(message: string) {
    ttsHint.value = message
    endAloudSession()
  }

  function persist() {
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        rate: rate.value,
        continuous: continuous.value,
        engine: engine.value,
        voiceURI: voiceURI.value,
        edgeVoice: edgeVoice.value,
      }),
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

  async function loadTtsMeta() {
    try {
      const meta = await api.get<TtsMeta>('/api/v1/tts/meta')
      edgeAvailable.value = !!meta.enabled
      edgeVoices.value = meta.voices || []
      if (meta.defaultVoice && edgeVoices.value.some((v) => v.id === meta.defaultVoice)) {
        if (!prefs.edgeVoice || prefs.edgeVoice === 'zh-CN-XiaoxiaoNeural') {
          edgeVoice.value = meta.defaultVoice
        }
      }
      if (engine.value === 'edge' && !edgeAvailable.value) {
        engine.value = 'browser'
        ttsHint.value = '服务端神经朗读未开启，已改用本机语音。'
      } else if (engine.value === 'edge') {
        ttsHint.value = ''
      }
    } catch {
      edgeAvailable.value = false
      if (engine.value === 'edge') {
        engine.value = 'browser'
        ttsHint.value = '无法连接朗读服务，已改用本机语音。'
      }
    }
  }

  watch([rate, continuous, engine, voiceURI, edgeVoice], persist)

  function clearAudio() {
    if (audio) {
      audio.pause()
      audio.removeAttribute('src')
      audio.load()
      audio = null
    }
    if (audioUrl) {
      URL.revokeObjectURL(audioUrl)
      audioUrl = null
    }
  }

  function stop() {
    gen += 1
    sentenceIndex.value = -1
    speaking.value = false
    paused.value = false
    abort?.abort()
    abort = null
    clearAudio()
    if (typeof speechSynthesis !== 'undefined') speechSynthesis.cancel()
  }

  function pause() {
    if (!speaking.value) return
    if (engine.value === 'edge' && audio) {
      audio.pause()
      paused.value = true
      return
    }
    if (typeof speechSynthesis === 'undefined') return
    speechSynthesis.pause()
    paused.value = true
  }

  function resume() {
    if (!speaking.value) return
    if (engine.value === 'edge' && audio) {
      void audio.play()
      paused.value = false
      return
    }
    if (typeof speechSynthesis === 'undefined') return
    speechSynthesis.resume()
    paused.value = false
  }

  function speakOneBrowser(text: string, my: number): Promise<'end' | 'cancel'> {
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

  function speakOneEdge(text: string, my: number): Promise<'end' | 'cancel'> {
    return new Promise((resolve) => {
      abort?.abort()
      abort = new AbortController()
      void fetchTtsSpeak(
        { text, voice: edgeVoice.value, rateSlider: rate.value },
        abort.signal,
      )
        .then((blob) => {
          if (my !== gen) {
            resolve('cancel')
            return
          }
          if (!blob.size) {
            if (my === gen) failAloud('朗读返回空音频，请确认后端已重启并重试')
            resolve('cancel')
            return
          }
          clearAudio()
          const url = URL.createObjectURL(blob)
          audioUrl = url
          audio = new Audio(url)
          audio.onended = () => resolve(my === gen ? 'end' : 'cancel')
          audio.onerror = () => {
            if (my === gen) failAloud('音频无法播放，可尝试本机系统语音')
            resolve('cancel')
          }
          void audio.play().catch((err) => {
            if (my === gen) {
              const blocked = err instanceof DOMException && err.name === 'NotAllowedError'
              failAloud(blocked ? '浏览器阻止自动播放，请先再点一次「朗读」' : '播放失败，可改试本机系统语音')
            }
            resolve('cancel')
          })
        })
        .catch((err: unknown) => {
          if (my === gen) {
            const msg = err instanceof ApiError ? err.message : '朗读请求失败'
            failAloud(msg.includes('语音合成') ? `${msg}（需重启后端）` : msg)
          }
          resolve('cancel')
        })
    })
  }

  async function speakSentences(sentences: string[], onQueueEnd: () => Promise<string[] | null> | string[] | null) {
    const useEdge = engine.value === 'edge' && edgeAvailable.value
    if (!useEdge && typeof speechSynthesis === 'undefined') return
    stop()
    const my = gen
    speaking.value = true
    paused.value = false
    if (!useEdge) {
      await new Promise((r) => window.setTimeout(r, 40))
      if (my !== gen) return
    }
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
        const speakOne = useEdge ? speakOneEdge : speakOneBrowser
        const result = await speakOne(queue[i], my)
        if (result !== 'end' || my !== gen) {
          if (my === gen && speaking.value && !ttsHint.value) endAloudSession()
          return
        }
      }
      queue = []
      sentenceIndex.value = -1
      if (!continuous.value) break
    }
    if (my === gen) endAloudSession()
  }

  onMounted(() => {
    void loadTtsMeta()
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
    engine,
    voiceURI,
    edgeVoice,
    voices,
    edgeVoices,
    edgeAvailable,
    ttsHint,
    sentenceIndex,
    hasZh,
    speakSentences,
    pause,
    resume,
    stop,
    unlockPlayback,
    refreshVoices,
    loadTtsMeta,
  }
}