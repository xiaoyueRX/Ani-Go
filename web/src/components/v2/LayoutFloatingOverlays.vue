<script setup lang="ts">
import { Antenna, Sparkles, TriangleAlert } from 'lucide-vue-next'
import type { Toast } from '../../composables/useLayoutShell'
import LayoutUpdateCard from './LayoutUpdateCard.vue'

defineProps<{
  toasts: Toast[]
  hasNewVersion: boolean
  latestVersion: string
  updating: boolean
  updateProgress: { message: string; progress: number }
  canSelfUpdate: boolean
}>()

const emit = defineEmits<{
  (e: 'dismiss-update'): void
  (e: 'trigger-update'): void
}>()
</script>

<template>
  <transition-group name="page">
    <div
      v-for="item in toasts"
      :key="item.id"
      class="pointer-events-auto v2-panel shadow-2xl px-4 py-3 w-[calc(100vw-2rem)] sm:w-auto sm:min-w-[260px] max-w-[calc(100vw-2rem-env(safe-area-inset-left,0px)-env(safe-area-inset-right,0px))] sm:max-w-sm flex items-center gap-2.5 border"
      :class="{
        'border-[var(--v2-accent)]/40': item.type === 'success',
        'border-red-500/40 text-red-400': item.type === 'error',
        'border-sky-500/40 text-sky-400': item.type === 'info',
      }"
    >
      <Sparkles v-if="item.type === 'success'" :size="16" class="text-[var(--v2-accent)] shrink-0" />
      <TriangleAlert v-else-if="item.type === 'error'" :size="16" class="text-red-400 shrink-0" />
      <Antenna v-else :size="16" class="text-sky-400 shrink-0" />
      <span class="text-xs font-semibold text-[var(--v2-ink)]">{{ item.message }}</span>
    </div>
  </transition-group>
  <LayoutUpdateCard
    v-if="hasNewVersion"
    :latest-version="latestVersion"
    :updating="updating"
    :update-progress="updateProgress"
    :can-self-update="canSelfUpdate"
    @dismiss="emit('dismiss-update')"
    @trigger-update="emit('trigger-update')"
  />
</template>
