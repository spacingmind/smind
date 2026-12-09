<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useData } from 'vitepress'

const { isDark } = useData()
const apiUrl = (import.meta as any).env?.VITE_AI_SEARCH_URL || 'https://search-for-agents.spacingmind.com'

const bubble = ref<any>(null)
const loaded = ref(false)
let mountPromise: Promise<void> | null = null

async function ensureLoaded() {
  if (loaded.value) return
  if (typeof window === 'undefined') return
  await import('@cloudflare/ai-search-snippet/chat')
  await customElements.whenDefined('chat-bubble-snippet')
  loaded.value = true
}

async function mountBubble() {
  if (mountPromise) return mountPromise
  const run = async () => {
    await ensureLoaded()
    if (bubble.value) return
    const el = document.createElement('chat-bubble-snippet') as any
    el.setAttribute('api-url', apiUrl)
    el.setAttribute('placeholder', 'Ask about sMind...')
    el.setAttribute('theme', isDark.value ? 'dark' : 'light')
    el.setAttribute('hide-branding', 'true')
    el.setAttribute('translations', JSON.stringify({
      chatTitle: 'Ask sMind',
      chatPlaceholder: 'Ask about sMind...',
      chatEmptyTitle: 'Ask about sMind',
      chatEmptyDescription: 'Questions on setup, worktrees, providers, or orchestration.',
      assistantAvatar: 'sM',
    }))
    document.body.appendChild(el)
    bubble.value = el
  }
  mountPromise = run()
  try {
    await mountPromise
  } finally {
    mountPromise = null
  }
}

let timer: any = null
const onInteract = () => { mountBubble().catch(() => {}) }

function schedule() {
  if (typeof window === 'undefined') return
  const run = () => { mountBubble().catch(() => {}) }
  if ('requestIdleCallback' in window) {
    timer = (window as any).requestIdleCallback(run, { timeout: 2000 })
  } else {
    timer = setTimeout(run, 2000)
  }
}

watch(isDark, (v) => {
  if (bubble.value) bubble.value.setAttribute('theme', v ? 'dark' : 'light')
})

onMounted(() => {
  schedule()
  window.addEventListener('pointerdown', onInteract, { once: true })
  window.addEventListener('keydown', onInteract, { once: true })
})

onBeforeUnmount(() => {
  try {
    if (timer && 'cancelIdleCallback' in window) (window as any).cancelIdleCallback(timer)
  } catch {}
  try { clearTimeout(timer) } catch {}
  window.removeEventListener('pointerdown', onInteract)
  window.removeEventListener('keydown', onInteract)
  try { bubble.value?.remove?.() } catch {}
  bubble.value = null
})
</script>

<template></template>
