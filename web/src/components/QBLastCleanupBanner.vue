<script setup lang="ts">
import { X } from 'lucide-vue-next'
import type { OrphanCleanupResult } from '../composables/useQBHealthPanel'

defineProps<{
  result: OrphanCleanupResult
}>()

const emit = defineEmits<{
  (e: 'dismiss'): void
}>()
</script>

<template>
  <div class="px-4 sm:px-5 py-3 bg-[var(--v2-surface-2)]/60">
    <div class="flex items-start justify-between gap-3">
      <div class="space-y-1 text-xs min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-2">
          <span
            class="font-semibold"
            :class="result.failed.length > 0 ? 'text-amber-400' : 'text-emerald-400'"
          >
            {{ $t('downloads.orphans.lastResultTitle') }}
          </span>
          <span class="font-mono text-[11px] text-[var(--v2-ink-muted)]">
            {{ $t('downloads.orphans.lastResultCounts', {
              deleted: result.deleted.length,
              skipped: result.skipped.length,
              failed: result.failed.length,
            }) }}
          </span>
        </div>
        <p class="break-words text-[var(--v2-ink-muted)]">{{ result.message }}</p>
        <ul v-if="result.failed.length > 0" class="space-y-0.5 text-red-400 font-mono text-[11px]">
          <li v-for="fail in result.failed" :key="fail.hash" class="break-all">
            #{{ fail.hash.slice(0, 8) }} {{ fail.name || '' }} — {{ fail.error }}
          </li>
        </ul>
      </div>
      <button type="button" class="p-1 rounded shrink-0 hover:bg-[var(--v2-surface-3)]" :aria-label="$t('common.close')" @click="emit('dismiss')">
        <X :size="13" />
      </button>
    </div>
  </div>
</template>
