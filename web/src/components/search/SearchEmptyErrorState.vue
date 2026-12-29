<script setup lang="ts">
import SearchIdlePanel from './SearchIdlePanel.vue'

defineProps<{
  hasSearched: boolean
  error: string
  searchHistory: string[]
}>()

const emit = defineEmits<{
  (e: 'quick-search', q: string): void
  (e: 'remove-history', q: string): void
  (e: 'clear-history'): void
}>()
</script>

<template>
  <SearchIdlePanel
    :has-searched="hasSearched"
    :error="error"
    :search-history="searchHistory"
    @quick-search="q => emit('quick-search', q)"
    @remove-history="q => emit('remove-history', q)"
    @clear-history="emit('clear-history')"
  />
</template>
