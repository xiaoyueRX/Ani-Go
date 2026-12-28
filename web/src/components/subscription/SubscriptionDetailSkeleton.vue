<template>
  <div class="space-y-5">
    <section class="v2-panel p-5 sm:p-7 flex flex-col lg:flex-row gap-6 lg:gap-8 animate-pulse">
      <div class="w-full lg:w-52 xl:w-60 shrink-0 flex justify-center lg:justify-start">
        <div class="w-full max-w-[210px] lg:max-w-none aspect-[2/3] rounded-xl bg-[var(--v2-surface-2)]"></div>
      </div>
      <div class="flex-1 min-w-0 space-y-4">
        <div class="h-7 w-2/3 rounded-lg bg-[var(--v2-surface-2)]"></div>
        <div class="flex flex-wrap gap-2">
          <div class="h-5 w-16 rounded-full bg-[var(--v2-surface-2)]"></div>
          <div class="h-5 w-20 rounded-full bg-[var(--v2-surface-2)]"></div>
          <div class="h-5 w-24 rounded-full bg-[var(--v2-surface-2)]"></div>
        </div>
        <div class="space-y-2 pt-2">
          <div class="h-3.5 w-full rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3.5 w-5/6 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3.5 w-2/3 rounded bg-[var(--v2-surface-2)]"></div>
        </div>
        <div class="flex flex-wrap gap-2 pt-3">
          <div class="h-9 w-28 rounded-lg bg-[var(--v2-surface-2)]"></div>
          <div class="h-9 w-24 rounded-lg bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>
    </section>
    <section class="v2-panel p-5 space-y-3 animate-pulse">
      <div class="h-5 w-40 rounded bg-[var(--v2-surface-2)]"></div>
      <div v-for="i in 4" :key="i" class="h-12 w-full rounded-xl bg-[var(--v2-surface-2)]"></div>
    </section>
  </div>
</template>
