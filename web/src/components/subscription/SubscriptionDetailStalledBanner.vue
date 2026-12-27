<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Trash2 } from 'lucide-vue-next'

defineProps<{
  stalledEpisodes: number
  stallTimeoutHours: number
}>()

defineEmits<{
  cleanup: []
}>()

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <Transition name="fade">
    <div
      v-if="stalledEpisodes > 0"
      class="v2-panel border-amber-500/35 bg-amber-500/10 text-amber-400 p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center gap-4"
    >
      <div class="flex items-start gap-3.5 flex-1 min-w-0">
        <div class="w-10 h-10 rounded-xl bg-amber-500/15 flex items-center justify-center shrink-0">
          <AlertTriangle :size="20" />
        </div>
        <div class="flex-1 min-w-0">
          <h3 class="text-sm font-bold">{{ t('detail.warning.title') }}</h3>
          <p class="text-xs opacity-90 mt-1 leading-relaxed break-words">
            {{ t('detail.warning.desc', { count: stalledEpisodes }) }}
            <span v-if="stallTimeoutHours > 0" class="font-mono opacity-75 ml-1">({{ stallTimeoutHours }}h)</span>
          </p>
        </div>
      </div>
      <button
        type="button"
        class="v2-btn v2-btn-sm border-amber-500/40 bg-amber-500/15 text-amber-300 hover:bg-amber-500/25 shrink-0 self-start sm:self-center"
        @click="$emit('cleanup')"
      >
        <Trash2 :size="13" />
        <span>{{ t('detail.stalledCleanup.btn') }}</span>
      </button>
    </div>
  </Transition>
</template>
