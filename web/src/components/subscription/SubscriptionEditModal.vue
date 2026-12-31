<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { X } from 'lucide-vue-next'
import SubscriptionEditForm from '../SubscriptionEditForm.vue'

const props = defineProps<{
  show: boolean
  sub: any
}>()

const emit = defineEmits<{
  (e: 'save', payload: Record<string, any>): void
  (e: 'close'): void
}>()

const { t } = useI18n()
const editDialog = ref<HTMLDialogElement | null>(null)

watch(
  () => props.show,
  (open) => {
    if (open) {
      if (editDialog.value && !editDialog.value.open) {
        editDialog.value.showModal?.()
      }
    } else if (editDialog.value?.open) {
      editDialog.value.close?.()
    }
  }
)
</script>

<template>
  <dialog
    ref="editDialog"
    role="dialog"
    aria-modal="true"
    aria-labelledby="subscription-edit-title"
    class="fixed inset-0 m-auto w-[min(94vw,42rem)] max-h-[90dvh] rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] p-0 text-[var(--v2-ink)] shadow-2xl backdrop:bg-black/60 backdrop:backdrop-blur-xs"
    @cancel.prevent="emit('close')"
    @click.self="emit('close')"
    @close="emit('close')"
  >
    <div class="p-5 sm:p-6 max-h-[90dvh] overflow-y-auto overscroll-contain">
      <div class="flex items-center justify-between mb-6 pb-3 border-b border-[var(--v2-border)]">
        <div>
          <h3 id="subscription-edit-title" class="text-lg font-bold text-[var(--v2-ink)]">{{ t('detail.edit.title') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('detail.edit.subtitle') }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2" :aria-label="t('common.close')" @click="emit('close')">
          <X :size="16" />
        </button>
      </div>

      <SubscriptionEditForm
        v-if="show"
        :sub="sub"
        @save="(payload) => emit('save', payload)"
        @cancel="emit('close')"
      />
    </div>
  </dialog>
</template>
