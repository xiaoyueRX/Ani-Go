<script setup lang="ts">
import { Check, Image } from 'lucide-vue-next'

defineProps<{
  coverUrl: string
  title: string
  source?: string
  isSubscribed: boolean
  variant?: 'desktop' | 'mobile'
}>()
</script>

<template>
  <!-- 移动端顶部缩略海报 -->
  <div
    v-if="variant === 'mobile'"
    class="md:hidden w-16 sm:w-20 aspect-[2/3] rounded-xl overflow-hidden shrink-0 border border-[var(--v2-border)] bg-[var(--v2-surface-2)]"
  >
    <img
      v-if="coverUrl"
      :src="coverUrl"
      :alt="title"
      class="w-full h-full object-cover"
      decoding="async"
      referrerpolicy="no-referrer"
    />
    <div v-else class="w-full h-full flex items-center justify-center text-[var(--v2-ink-subtle)]/40">
      <Image :size="20" />
    </div>
  </div>

  <!-- 桌面端左侧竖版海报栏 -->
  <div
    v-else
    class="hidden md:block md:w-[220px] lg:w-[290px] shrink-0 relative bg-[var(--v2-surface-2)] border-r border-[var(--v2-border)] min-h-[420px]"
  >
    <img
      v-if="coverUrl"
      :src="coverUrl"
      :alt="title"
      class="w-full h-full object-cover"
      decoding="async"
      referrerpolicy="no-referrer"
    />
    <div v-else class="w-full h-full flex items-center justify-center text-[var(--v2-ink-subtle)]/40">
      <Image :size="36" />
    </div>
    <div class="absolute inset-x-0 bottom-0 h-20 bg-gradient-to-t from-black/75 via-black/25 to-transparent pointer-events-none"></div>
    <div class="absolute top-3 left-3 flex items-center gap-1.5">
      <span class="px-2 py-0.5 rounded-md bg-black/65 backdrop-blur-sm text-[11px] font-semibold text-white border border-white/15">
        {{ source || 'Mikan' }}
      </span>
    </div>
    <div v-if="isSubscribed" class="absolute bottom-3 left-3 flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-emerald-500/90 text-white text-[11px] font-semibold shadow">
      <Check :size="12" />
      <span>{{ $t('schedule.modal.alreadySubscribed') }}</span>
    </div>
  </div>
</template>
