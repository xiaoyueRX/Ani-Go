<script setup lang="ts">
import { ref, watch } from 'vue'
import { X } from 'lucide-vue-next'

const props = defineProps<{
  open: boolean
  url: string
  title: string
  savePath: string
  adding: boolean
  error: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'submit'): void
  (e: 'update:url', val: string): void
  (e: 'update:title', val: string): void
  (e: 'update:savePath', val: string): void
}>()

const addDialog = ref<HTMLDialogElement | null>(null)

watch(() => props.open, open => {
  if (open) addDialog.value?.showModal()
  else addDialog.value?.close()
})
</script>

<template>
  <dialog
    ref="addDialog"
    role="dialog"
    aria-modal="true"
    aria-labelledby="download-add-title"
    class="fixed inset-0 m-auto w-[min(92vw,32rem)] max-h-[90dvh] rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] p-0 text-[var(--v2-ink)] shadow-2xl backdrop:bg-black/60 backdrop:backdrop-blur-xs"
    @cancel="adding && $event.preventDefault()"
    @click.self="!adding && emit('close')"
    @close="emit('close')"
  >
    <div class="p-5 max-h-[90dvh] overflow-y-auto">
      <form class="space-y-4" @submit.prevent="emit('submit')">
        <div class="flex items-center justify-between">
          <div>
            <h3 id="download-add-title" class="text-base font-bold text-[var(--v2-ink)]">{{ $t('downloads.action.newDownload') }}</h3>
            <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('downloads.action.addDescription') }}</p>
          </div>
          <button type="button" class="p-1 rounded hover:bg-[var(--v2-surface-2)]" :aria-label="$t('common.close')" :disabled="adding" @click="emit('close')"><X :size="14" /></button>
        </div>
        <div class="space-y-3">
          <div>
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1" for="download-url">{{ $t('downloads.action.link') }}</label>
            <input
              id="download-url"
              type="text"
              autocomplete="off"
              :spellcheck="false"
              :disabled="adding"
              :value="url"
              class="v2-input font-mono text-xs"
              placeholder="magnet:?xt=… / https://…/file.torrent"
              @input="emit('update:url', ($event.target as HTMLInputElement).value)"
            />
          </div>
          <div>
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1" for="download-title">{{ $t('downloads.action.taskTitle') }}</label>
            <input
              id="download-title"
              type="text"
              :disabled="adding"
              :value="title"
              class="v2-input text-xs"
              placeholder="Example 01 [1080p]"
              @input="emit('update:title', ($event.target as HTMLInputElement).value)"
            />
          </div>
          <div>
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1" for="download-directory">{{ $t('downloads.action.directory') }}</label>
            <input
              id="download-directory"
              type="text"
              :disabled="adding"
              :value="savePath"
              class="v2-input text-xs"
              :placeholder="$t('downloads.action.defaultDirectory')"
              @input="emit('update:savePath', ($event.target as HTMLInputElement).value)"
            />
          </div>
        </div>
        <p v-if="error" role="alert" class="text-xs text-red-400">{{ error }}</p>
        <div class="flex items-center justify-end gap-2 pt-1">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('close')" :disabled="adding">{{ $t('downloads.action.cancel') }}</button>
          <button class="v2-btn v2-btn-primary v2-btn-sm" type="submit" :disabled="adding || !url.trim()">
            <span v-if="adding" class="inline-block h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
            <span v-else>{{ $t('downloads.action.start') }}</span>
          </button>
        </div>
      </form>
    </div>
  </dialog>
</template>
