<script setup lang="ts">
defineProps<{
  source: string
  defaultSubgroups: string[]
  modalGroups: { name: string; rss_url: string }[]
  modalGroupsLoading: boolean
  modalGroupsError: string
  modalSelectedSubgroups: Set<string>
  modalSubscribing: boolean
  highlightSubgroupList: boolean
  commonSubgroups: string[]
  isDefaultSubgroup: (name: string) => boolean
}>()

const emit = defineEmits<{
  (e: 'openDefaultEditor'): void
  (e: 'toggleSubgroup', name: string): void
}>()
</script>

<template>
  <div class="space-y-3">
    <!-- 默认字幕组提示条 -->
    <div class="flex flex-wrap sm:flex-nowrap items-center justify-between gap-2 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] px-3 py-2 text-[11px]">
      <span class="text-[var(--v2-ink-muted)] min-w-0 flex-1 truncate">
        <template v-if="defaultSubgroups.length > 0">
          {{ $t('schedule.modal.defaultSummary', { groups: defaultSubgroups.join('、') }) }}
        </template>
        <template v-else>
          {{ $t('schedule.modal.defaultNone') }}
        </template>
      </span>
      <button
        type="button"
        class="text-[var(--v2-accent)] font-semibold hover:underline shrink-0 whitespace-nowrap cursor-pointer"
        @click="emit('openDefaultEditor')"
      >
        {{ defaultSubgroups.length > 0 ? $t('schedule.modal.editDefault') : $t('schedule.modal.setDefault') }}
      </button>
    </div>

    <!-- Mikan 专属字幕组多选列表 -->
    <template v-if="source === 'Mikan'">
      <div
        v-if="modalGroupsLoading"
        data-testid="schedule-subgroups-skeleton"
        class="space-y-2 py-1"
      >
        <div class="text-xs text-[var(--v2-ink-muted)]">{{ $t('schedule.modal.loadingGroups') }}</div>
        <div class="space-y-1.5 animate-pulse">
          <div v-for="i in 3" :key="i" class="h-9 w-full rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)]"></div>
        </div>
      </div>
      <div
        v-else-if="modalGroups.length > 0"
        class="space-y-2"
        :class="{ 'ring-2 ring-[var(--v2-accent)]/60 rounded-xl p-1.5 -m-1.5 transition-all': highlightSubgroupList }"
      >
        <div class="flex items-center justify-between gap-2 text-[11px]">
          <p class="font-semibold text-[var(--v2-ink-muted)] min-w-0 truncate">{{ $t('schedule.modal.pickMikanGroup') }}</p>
          <span v-if="modalSelectedSubgroups.size > 0" class="tabular-nums text-[var(--v2-accent)] font-semibold shrink-0 whitespace-nowrap">
            {{ $t('schedule.modal.selectedCount', { count: modalSelectedSubgroups.size }) }}
          </span>
        </div>
        <div class="space-y-1.5 max-h-56 overflow-y-auto pr-0.5">
          <label
            v-for="g in modalGroups"
            :key="g.rss_url"
            class="w-full rounded-lg border px-3 py-2 flex items-center gap-2.5 text-left text-xs transition-colors cursor-pointer select-none min-w-0"
            :class="modalSelectedSubgroups.has(g.name)
              ? 'bg-[var(--v2-accent)]/12 border-[var(--v2-accent)] text-[var(--v2-ink)]'
              : 'v2-panel-muted hover:border-[var(--v2-accent)]/40 text-[var(--v2-ink)]'"
          >
            <input
              type="checkbox"
              class="h-4 w-4 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer shrink-0"
              :checked="modalSelectedSubgroups.has(g.name)"
              :disabled="modalSubscribing"
              @change="emit('toggleSubgroup', g.name)"
            />
            <span class="truncate font-medium flex-1 min-w-0">{{ g.name }}</span>
            <span v-if="isDefaultSubgroup(g.name)" class="px-1.5 py-0.5 rounded bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] text-[10px] font-semibold shrink-0 whitespace-nowrap">
              {{ $t('schedule.modal.defaultTag') }}
            </span>
          </label>
        </div>
      </div>
      <div
        v-else-if="modalGroupsError"
        role="alert"
        data-testid="schedule-subgroups-error"
        class="rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-xs text-amber-300 break-words leading-relaxed"
      >
        {{ modalGroupsError }}
      </div>
      <div
        v-else
        data-testid="schedule-subgroups-empty"
        class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/70 px-3 py-2 text-[11px] text-[var(--v2-ink-muted)] break-words leading-relaxed"
      >
        {{ $t('schedule.modal.groupsEmpty') }}
      </div>
    </template>
    <div
      v-else-if="source"
      data-testid="schedule-non-mikan-hint"
      class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/70 px-3 py-2 text-[11px] text-[var(--v2-ink-muted)] break-words leading-relaxed"
    >
      {{ $t('schedule.modal.nonMikanSourceHint', { source }) }}
    </div>

    <!-- 通用字幕组快捷芯片 -->
    <div
      v-if="source !== 'Mikan' || (!modalGroupsLoading && modalGroups.length === 0)"
      class="space-y-2"
      :class="{ 'ring-2 ring-[var(--v2-accent)]/60 rounded-xl p-1.5 -m-1.5 transition-all': highlightSubgroupList }"
    >
      <div class="flex items-center justify-between gap-2 text-[11px]">
        <p class="font-semibold text-[var(--v2-ink-muted)] min-w-0 truncate">{{ $t('schedule.modal.quickSubgroups') }}</p>
        <span v-if="modalSelectedSubgroups.size > 0" class="tabular-nums text-[var(--v2-accent)] font-semibold shrink-0 whitespace-nowrap">
          {{ $t('schedule.modal.selectedCount', { count: modalSelectedSubgroups.size }) }}
        </span>
      </div>
      <div class="flex flex-wrap gap-1.5">
        <label
          v-for="grp in commonSubgroups.slice(0, 6)"
          :key="grp"
          class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] border transition-colors cursor-pointer select-none max-w-full"
          :class="modalSelectedSubgroups.has(grp)
            ? 'bg-[var(--v2-accent)]/15 border-[var(--v2-accent)] text-[var(--v2-accent)] font-semibold'
            : 'bg-[var(--v2-surface-2)] border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
        >
          <input
            type="checkbox"
            class="h-3.5 w-3.5 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer shrink-0"
            :checked="modalSelectedSubgroups.has(grp)"
            :disabled="modalSubscribing"
            @change="emit('toggleSubgroup', grp)"
          />
          <span class="truncate">{{ grp }}</span>
          <span v-if="isDefaultSubgroup(grp)" class="text-[10px] font-bold opacity-85 shrink-0">·{{ $t('schedule.modal.defaultTag') }}</span>
        </label>
      </div>
    </div>
  </div>
</template>
