<script setup lang="ts">
import { ref, watch } from 'vue'
import { Image } from 'lucide-vue-next'

const props = defineProps<{
  id: number
  src: string
  alt: string
}>()

const imgFailed = ref(false)
watch(() => props.src, () => {
  imgFailed.value = false
})
</script>

<template>
  <div class="w-full lg:w-52 xl:w-60 shrink-0 flex justify-center lg:justify-start">
    <div class="w-full max-w-[210px] lg:max-w-none aspect-[2/3] rounded-xl bg-[var(--v2-surface-2)] overflow-hidden shadow-lg border border-[var(--v2-border-strong)] relative">
      <img
        v-if="src && !imgFailed"
        :src="src"
        :alt="alt"
        class="w-full h-full object-cover"
        @error="imgFailed = true"
      />
      <div
        v-else
        data-testid="subscription-detail-cover-fallback"
        class="w-full h-full flex items-center justify-center text-[var(--v2-ink-subtle)]"
      >
        <Image :size="44" />
      </div>
      <div class="absolute top-2.5 left-2.5">
        <span class="bg-black/75 backdrop-blur-sm text-white text-[11px] font-mono font-semibold px-2 py-0.5 rounded-md border border-white/15">
          #{{ id }}
        </span>
      </div>
    </div>
  </div>
</template>
