<template>
  <div data-testid="schedule-skeleton" class="grid gap-6">
    <div v-for="i in 2" :key="i" class="space-y-3">
      <div class="h-5 w-28 bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
      <div class="grid gap-4 grid-cols-2 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-7">
        <div v-for="j in 6" :key="j" class="space-y-2">
          <div class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
          <div class="space-y-1.5 px-0.5">
            <div class="h-3 w-full bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
            <div class="h-3 w-2/3 bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
