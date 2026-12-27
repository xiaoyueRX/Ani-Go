<script setup lang="ts">
import { Check, RefreshCw, Play, AlertCircle } from 'lucide-vue-next'
defineProps<{ ctx: any }>()
</script>

<template>
        <!-- 自定义标题正则与 RSS 探针 -->
        <div v-if="ctx.activeTab === 'customRegex'" class="space-y-5">
          <div class="v2-panel p-5 sm:p-6 space-y-5">
            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <div class="flex items-center gap-2 flex-wrap">
                  <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.customRegexTab.title') }}</h3>
                  <span class="v2-pill font-mono text-[10px]">{{ $t('settings.customRegexTab.compiledCount', { count: ctx.customRegexCompiled.length }) }}</span>
                </div>
                <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.customRegexTab.desc') }}</p>
              </div>
              <button
                type="button"
                class="v2-btn v2-btn-primary v2-btn-sm shrink-0"
                @click="ctx.saveCustomRegex"
                :disabled="ctx.customRegexLoading || ctx.savingSettings"
              >
                <RefreshCw v-if="ctx.customRegexLoading" :size="13" class="animate-spin" />
                <Check v-else :size="13" />
                <span>{{ ctx.customRegexSaved ? $t('settings.customRegexTab.savedSuccess') : $t('settings.customRegexTab.saveAndReload') }}</span>
              </button>
            </div>

            <div class="grid grid-cols-1 md:grid-cols-2 gap-3.5">
              <div v-for="index in 10" :key="index - 1" class="v2-panel-muted p-3.5 space-y-2">
                <div class="flex items-center justify-between gap-2">
                  <label class="text-xs font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
                    <span class="font-mono text-[10px] px-1.5 py-0.5 rounded bg-[var(--v2-surface)] border border-[var(--v2-border)]">#{{ index - 1 }}</span>
                    <span>{{ $t('settings.customRegexTab.slotLabel', { index: index - 1 }) }}</span>
                  </label>
                  <span v-if="ctx.customRegexList[index - 1]?.trim()" class="text-[10px] font-semibold text-emerald-400">{{ $t('settings.p4.configured') }}</span>
                </div>
                <input
                  type="text"
                  v-model="ctx.customRegexList[index - 1]"
                  :placeholder="$t('settings.customRegexTab.slotPlaceholder')"
                  class="v2-input font-mono text-xs"
                />
              </div>
            </div>
          </div>

          <!-- 正则实时沙盒测试 -->
          <div class="v2-panel p-5 sm:p-6 space-y-4">
            <div>
              <h4 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2">
                <Play :size="15" class="text-[var(--v2-accent)]" />
                <span>{{ $t('settings.customRegexTab.testTitle') }}</span>
              </h4>
              <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.customRegexTab.testDesc') }}</p>
            </div>

            <div class="flex flex-col sm:flex-row gap-2.5">
              <input
                type="text"
                v-model="ctx.regexTestTitle"
                :placeholder="$t('settings.customRegexTab.testInputPlaceholder')"
                class="v2-input font-mono text-xs flex-1"
                @keydown.enter="ctx.runRegexTest"
              />
              <button
                type="button"
                class="v2-btn v2-btn-primary shrink-0"
                @click="ctx.runRegexTest"
                :disabled="ctx.regexTesting || !ctx.regexTestTitle.trim()"
              >
                <RefreshCw v-if="ctx.regexTesting" :size="14" class="animate-spin" />
                <Play v-else :size="14" />
                <span>{{ ctx.regexTesting ? $t('settings.customRegexTab.testing') : $t('settings.customRegexTab.testBtn') }}</span>
              </button>
            </div>

            <div v-if="ctx.regexTestResult" class="v2-panel-muted p-4 space-y-3">
              <div class="flex items-center justify-between border-b border-[var(--v2-border)] pb-2 text-xs">
                <span class="font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.customRegexTab.parseResult') }}</span>
                <span class="v2-pill text-[10px]">{{ $t('settings.p4.parsed') }}</span>
              </div>
              <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5 text-xs">
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)] col-span-2">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.animeTitle') }}</div>
                  <div class="font-bold font-mono truncate mt-0.5" :title="ctx.regexTestResult.title">{{ ctx.regexTestResult.title || '-' }}</div>
                </div>
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.subgroup') }}</div>
                  <div class="font-bold font-mono truncate mt-0.5">{{ ctx.regexTestResult.subgroup || $t('settings.p4.unrecognized') }}</div>
                </div>
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.resolution') }}</div>
                  <div class="font-bold font-mono text-[var(--v2-accent)] mt-0.5">{{ ctx.regexTestResult.resolution || $t('settings.p4.unknown') }}</div>
                </div>
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.season') }}</div>
                  <div class="font-bold font-mono text-emerald-400 mt-0.5">S{{ ctx.regexTestResult.season }}</div>
                </div>
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.episode') }}</div>
                  <div class="font-bold font-mono text-[var(--v2-accent)] mt-0.5">E{{ ctx.regexTestResult.episode }}</div>
                </div>
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.isBatch') }}</div>
                  <div class="font-semibold mt-0.5" :class="ctx.regexTestResult.is_batch ? 'text-amber-400' : 'text-[var(--v2-ink-muted)]'">
                    {{ ctx.regexTestResult.is_batch ? $t('settings.p4.batchLabel') : $t('settings.p4.singleLabel') }}
                  </div>
                </div>
                <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
                  <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.isSpecial') }}</div>
                  <div class="font-semibold mt-0.5" :class="ctx.regexTestResult.is_special ? 'text-[var(--v2-accent)]' : 'text-[var(--v2-ink-muted)]'">
                    {{ ctx.regexTestResult.is_special ? $t('settings.p4.specialLabel') : $t('settings.p4.regularLabel') }}
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- RSS 实时源深度探针 -->
          <div class="v2-panel p-5 sm:p-6 space-y-4">
            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.p4.rssProbeTitle') }}</h3>
                <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.p4.rssProbeDesc') }}</p>
              </div>
              <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.fillMikanRSS">
                {{ $t('settings.p4.fillMyMikanRss') }}
              </button>
            </div>

            <div class="flex flex-col sm:flex-row gap-2.5">
              <input
                type="text"
                v-model="ctx.rssInspectUrl"
                :placeholder="$t('settings.p10.rssUrlPlaceholder')"
                class="v2-input font-mono text-xs flex-1"
                @keydown.enter="ctx.runRSSInspect"
              />
              <button
                type="button"
                class="v2-btn v2-btn-primary shrink-0"
                @click="ctx.runRSSInspect"
                :disabled="ctx.rssInspectLoading || !ctx.rssInspectUrl.trim()"
              >
                <RefreshCw v-if="ctx.rssInspectLoading" :size="14" class="animate-spin" />
                <Play v-else :size="14" />
                <span>{{ ctx.rssInspectLoading ? $t('settings.p4.probing') : $t('settings.p4.startProbe') }}</span>
              </button>
            </div>

            <div v-if="ctx.rssInspectError" class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex items-center gap-2">
              <AlertCircle :size="15" />
              <span>{{ ctx.rssInspectError }}</span>
            </div>

            <div v-if="ctx.rssInspectResult" class="space-y-3 pt-1">
              <div class="v2-panel-muted p-3.5 flex items-center justify-between gap-3">
                <div class="min-w-0">
                  <div class="text-xs font-bold text-[var(--v2-ink)] truncate">{{ ctx.rssInspectResult.feed?.title || $t('settings.p4.rssFeedFallback') }}</div>
                  <div class="text-[10px] font-mono text-[var(--v2-ink-subtle)] truncate">{{ ctx.rssInspectResult.feed?.url }}</div>
                </div>
                <span class="v2-pill font-mono text-[10px] shrink-0">{{ $t('settings.p10.totalItemsCount', { count: ctx.rssInspectResult.total }) }}</span>
              </div>

              <div class="space-y-2.5 max-h-[440px] overflow-y-auto pr-1">
                <div v-for="(item, idx) in ctx.rssInspectResult.items" :key="idx" class="v2-panel-muted p-3.5 space-y-2 text-xs">
                  <div class="font-semibold font-mono text-[var(--v2-ink)] break-all">{{ item.title }}</div>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span v-if="item.parsed_title" class="badge badge-primary badge-xs">{{ item.parsed_title }}</span>
                    <span v-if="item.episode > 0" class="v2-pill font-mono text-[10px]">E{{ item.episode }}</span>
                    <span v-if="item.season > 0" class="v2-pill font-mono text-[10px]">S{{ item.season }}</span>
                    <span v-if="item.subgroup" class="v2-pill font-mono text-[10px]">{{ item.subgroup }}</span>
                    <span v-if="item.resolution" class="v2-pill font-mono text-[10px]">{{ item.resolution }}</span>
                    <span v-if="item.is_batch" class="badge badge-warning badge-xs">{{ $t('settings.p4.batchBadge') }}</span>
                    <span v-if="item.is_special" class="badge badge-neutral badge-xs">SP/OVA</span>
                  </div>
                  <div class="flex items-center justify-between text-[11px] font-mono text-[var(--v2-ink-subtle)] pt-1 border-t border-[var(--v2-border)]">
                    <span>{{ $t('settings.p10.pubDateLabel') }} {{ item.pub_date }}</span>
                    <span>{{ $t('settings.p10.sizeLabel') }} {{ (item.size / 1e6).toFixed(1) }} MB</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

</template>
