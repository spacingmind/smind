<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { useData } from 'vitepress'

const { isDark } = useData()
const apiUrl = (import.meta as any).env?.VITE_AI_SEARCH_URL || 'https://search-for-agents.spacingmind.com'

const bubble = ref<HTMLElement | null>(null)
const loaded = ref(false)

async function ensureLoaded() {
  if (loaded.value) return
  if (typeof window === 'undefined') return
  await import('@cloudflare/ai-search-snippet/chat')
  await customElements.whenDefined('chat-bubble-snippet')
  loaded.value = true
}

async function mountBubble() {
  await ensureLoaded()
  if (bubble.value) return
  const el = document.createElement('chat-bubble-snippet') as any
  el.setAttribute('api-url', apiUrl)
  el.setAttribute('placeholder', 'Ask about sMind...')
  el.setAttribute('theme', isDark.value ? 'dark' : 'light')
  document.body.appendChild(el)
  bubble.value = el
}

function schedule() {
  if (typeof window === 'undefined') return
  const run = () => { mountBubble().catch(() => {}) }
  if ('requestIdleCallback' in window) {
    (window as any).requestIdleCallback(run, { timeout: 2000 })
  } else {
    setTimeout(run, 2000)
  }
}

onMounted(() => {
  schedule()
  const onInteract = () => { mountBubble().catch(() => {}) }
  window.addEventListener('pointerdown', onInteract, { once: true })
  window.addEventListener('keydown', onInteract, { once: true })
  watch(isDark, (v) => {
    if (bubble.value) bubble.value.setAttribute('theme', v ? 'dark' : 'light')
  })
})
</script>

<template></template>
