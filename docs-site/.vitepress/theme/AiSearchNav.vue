<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useData } from 'vitepress'

const { isDark } = useData()
const apiUrl = (import.meta as any).env?.VITE_AI_SEARCH_URL || 'https://search-for-agents.spacingmind.com'

const modal = ref<any>(null)
const loaded = ref(false)
let mounting: Promise<void> | null = null

async function ensureLoaded() {
  if (loaded.value) return
  if (typeof window === 'undefined') return
  await import('@cloudflare/ai-search-snippet/search')
  await customElements.whenDefined('search-modal-snippet')
  loaded.value = true
}

async function openSearch() {
  if (mounting) {
    await mounting
  }
  const run = async () => {
    await ensureLoaded()
    if (!modal.value) {
      const el = document.createElement('search-modal-snippet') as any
      el.setAttribute('api-url', apiUrl)
      el.setAttribute('placeholder', 'Search sMind docs...')
      el.setAttribute('theme', isDark.value ? 'dark' : 'light')
      el.setAttribute('hide-branding', 'true')
      el.setAttribute('translations', JSON.stringify({
        placeholder: 'Search sMind docs...',
        modalEmptyStateDescription: 'Search sMind docs, CLI commands, and guides',
      }))
      el.setAttribute('shortcut', '__disabled__')
      document.body.appendChild(el)
      modal.value = el
    } else {
      modal.value.setAttribute('theme', isDark.value ? 'dark' : 'light')
    }
    const m = modal.value
    try {
      if (m?.isModalOpen?.()) {
        m.close?.()
      } else {
        m?.open?.()
      }
    } catch {}
  }
  mounting = run()
  try {
    await mounting
  } finally {
    mounting = null
  }
}

watch(isDark, (v) => {
  if (modal.value) modal.value.setAttribute('theme', v ? 'dark' : 'light')
})

const handler = (e: KeyboardEvent) => {
  if (e.defaultPrevented) return
  if ((e.metaKey || e.ctrlKey) && (e.key === 'k' || e.key === 'K')) {
    const isCurrentlyOpen = Boolean(modal.value?.isModalOpen?.())
    const target = e.target as HTMLElement | null
    if (!isCurrentlyOpen && target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return
    e.preventDefault()
    openSearch()
  }
}

onMounted(() => {
  window.addEventListener('keydown', handler)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handler)
  try {
    modal.value?.remove?.()
  } catch {}
  modal.value = null
})
</script>

<template>
  <button type="button" class="ai-search-trigger" aria-label="Search documentation" aria-haspopup="dialog" @click="openSearch">
    <svg class="ai-search-icon" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <circle cx="11" cy="11" r="8"></circle>
      <path d="m21 21-4.3-4.3"></path>
    </svg>
    <span class="ai-search-label">Search</span>
    <kbd class="ai-search-kbd">⌘K</kbd>
  </button>
</template>
