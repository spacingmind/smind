<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useData } from 'vitepress'

const { isDark } = useData()
const apiUrl = (import.meta as any).env?.VITE_AI_SEARCH_URL || 'https://search-for-agents.spacingmind.com'

const modal = ref<HTMLElement | null>(null)
const loaded = ref(false)

async function ensureLoaded() {
  if (loaded.value) return
  if (typeof window === 'undefined') return
  await import('@cloudflare/ai-search-snippet/search')
  await customElements.whenDefined('search-modal-snippet')
  loaded.value = true
}

async function openSearch() {
  await ensureLoaded()
  if (!modal.value) {
    const el = document.createElement('search-modal-snippet') as any
    el.setAttribute('api-url', apiUrl)
    el.setAttribute('placeholder', 'Search sMind docs...')
    el.setAttribute('theme', isDark.value ? 'dark' : 'light')
    el.setAttribute('use-meta-key', 'false')
    document.body.appendChild(el)
    modal.value = el
  } else {
    modal.value.setAttribute('theme', isDark.value ? 'dark' : 'light')
  }
  try {
    (modal.value as any).open?.()
  } catch {}
}

watch(isDark, (v) => {
  if (modal.value) modal.value.setAttribute('theme', v ? 'dark' : 'light')
})

onMounted(() => {
  const handler = (e: KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && (e.key === 'k' || e.key === 'K')) {
      const target = e.target as HTMLElement | null
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return
      e.preventDefault()
      openSearch()
    }
  }
  window.addEventListener('keydown', handler)
  ;(window as any).__aiSearchOpen = openSearch
  onBeforeUnmount(() => window.removeEventListener('keydown', handler))
})
</script>

<template>
  <button type="button" class="ai-search-trigger" aria-label="Search documentation" aria-haspopup="dialog" @click="openSearch">
    <span class="ai-search-label">Search</span>
    <kbd class="ai-search-kbd">⌘K</kbd>
  </button>
</template>
