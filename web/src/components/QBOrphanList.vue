<script setup lang="ts">
import { Shield } from 'lucide-vue-next'
import type { OrphanTorrent } from './QBHealthPanel.vue'

defineProps<{
  orphans: OrphanTorrent[]
  selectedHashes: string[]
  selectedSet: Set<string>
  maxBatch: number
  formatSize: (bytes?: number) => string
  formatProgress: (p?: number) => string
  translateReason: (reason: string) => string
}>()

const emit = defineEmits<{
  toggleSelection: [hash: string]
}>()
</script>

<template>
  <div class="space-y-2 max-h-72 overflow-y-auto pr-0.5">
    <label
      v-for="orphan in orphans"
      :key="orphan.hash"
      class="v2-panel-muted px-3 py-2.5 flex items-start gap-3 transition-colors"
      :class="orphan.protected
        ? 'opacity-75 cursor-not-allowed'
        : 'cursor-pointer hover:border-[var(--v2-border-strong)]'"
    >
      <input
        type="checkbox"
        class="checkbox checkbox-xs checkbox-error mt-1 shrink-0"
        :checked="selectedSet.has(orphan.hash)"
        :disabled="orphan.protected || (!selectedSet.has(orphan.hash) && selectedHashes.length >= maxBatch)"
        @change="emit('toggleSelection', orphan.hash)"
      />

      <div class="min-w-0 flex-1 space-y-1">
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-xs font-semibold text-[var(--v2-ink)] break-all">{{ orphan.name }}</span>
          <span class="px-1.5 py-0.5 rounded border border-[var(--v2-border)] bg-[var(--v2-surface)] font-mono text-[10px] text-[var(--v2-ink-muted)]">
            {{ orphan.status }}
          </span>
          <span
            v-for="reason in orphan.reasons"
            :key="reason"
            class="px-1.5 py-0.5 rounded border text-[10px] font-semibold"
            :class="reason === 'missing_files'
              ? 'bg-red-500/15 text-red-400 border-red-500/35'
              : 'bg-amber-500/15 text-amber-400 border-amber-500/35'"
          >
            {{ translateReason(reason) }}
          </span>
          <span
            v-if="orphan.protected"
            class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-sky-500/35 bg-sky-500/12 text-sky-400 text-[10px] font-semibold"
          >
            <Shield :size="10" />
            <span>{{ $t('downloads.orphans.protectedBadge') }}</span>
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--v2-ink-subtle)]">
          <span>#{{ orphan.hash.slice(0, 8) }}</span>
          <span>•</span>
          <span>{{ formatSize(orphan.size) }}</span>
          <span>•</span>
          <span>{{ formatProgress(orphan.progress) }}</span>
          <template v-if="orphan.category">
            <span>•</span>
            <span>{{ orphan.category }}</span>
          </template>
        </div>

        <div
          v-if="orphan.protected && orphan.protected_reasons?.length"
          class="text-[11px] text-sky-400/90"
        >
          {{ $t('downloads.orphans.protectedReasonPrefix') }}
          {{ orphan.protected_reasons.map(translateReason).join(' · ') }}
        </div>
      </div>
    </label>
  </div>
</template>
