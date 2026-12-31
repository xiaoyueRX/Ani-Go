<script setup lang="ts">
import { Antenna, RefreshCw, ExternalLink } from 'lucide-vue-next'
defineProps<{ ctx: any }>()
</script>

<template>
        <!-- Mikan / Bangumi 镜像测速与授权卡片 -->
        <div v-if="ctx.activeTab === 'mikan' || ctx.activeTab === 'bangumi'" class="v2-panel p-5 sm:p-6 space-y-4">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.mikan.mirrorAudit') }}</h3>
              <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.p4.mirrorDesc') }}</p>
            </div>
            <div class="flex items-center gap-2">
              <button v-if="ctx.activeTab === 'bangumi'" type="button" class="v2-btn v2-btn-sm" @click="ctx.connectBangumi">
                <ExternalLink :size="13" />
                <span>Bangumi OAuth</span>
              </button>
              <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="ctx.mirrorTesting" @click="ctx.testMirrors">
                <RefreshCw :size="13" :class="{ 'animate-spin': ctx.mirrorTesting }" />
                <span>{{ ctx.mirrorTesting ? $t('settings.p4.mirrorTesting') : $t('settings.p4.mirrorStart') }}</span>
              </button>
            </div>
          </div>

          <div v-if="ctx.mirrorResults.length > 0" class="grid sm:grid-cols-3 gap-2.5">
            <button
              v-for="m in ctx.mirrorResults"
              :key="m.domain"
              type="button"
              :disabled="!m.ok"
              :title="!m.ok ? $t('settings.p4.mirrorUnreachable') : m.domain"
              @click="m.ok && ctx.selectMirror(m.domain)"
              class="v2-panel-muted p-3 text-left flex items-center justify-between transition-colors"
              :class="[
                m.ok ? 'hover:border-[var(--v2-accent)]/50 cursor-pointer' : 'opacity-50 cursor-not-allowed',
                { 'border-[var(--v2-accent)]': m.ok && ctx.selectedMirror === m.domain }
              ]"
            >
              <span class="text-xs font-mono font-semibold truncate">{{ m.domain }}</span>
              <span class="text-xs font-mono" :class="m.ok ? 'text-emerald-400' : 'text-red-400'">
                {{ m.ok ? `${m.latency_ms}ms` : $t('settings.p4.mirrorUnreachable') }}
              </span>
            </button>
          </div>
        </div>

        <!-- Bangumi OAuth 授权横幅 -->
        <div v-if="ctx.activeTab === 'bangumi'" class="v2-panel p-5 sm:p-6 space-y-4">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div class="flex items-start gap-3 min-w-0">
              <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Antenna :size="20" />
              </div>
              <div class="min-w-0 space-y-1">
                <div class="flex items-center gap-2 flex-wrap">
                  <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.bangumi.connectTitle') }}</h3>
                  <span v-if="ctx.getVal('BGMTV_USERNAME')" class="v2-pill text-[10px] border-emerald-500/35 bg-emerald-500/12 text-emerald-400">
                    {{ $t('settings.bangumi.bound') }}: {{ ctx.getVal('BGMTV_USERNAME') }}
                  </span>
                  <span v-else class="v2-pill text-[10px]">{{ $t('settings.bangumi.unconnected') }}</span>
                </div>
                <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.bangumi.connectDesc') }}</p>
              </div>
            </div>
            <button type="button" @click="ctx.connectBangumi" class="v2-btn v2-btn-primary v2-btn-sm shrink-0">
              <Antenna :size="14" />
              <span>{{ $t('settings.bangumi.connectNow') }}</span>
            </button>
          </div>
          <div class="v2-panel-muted p-3.5 text-xs text-[var(--v2-ink-muted)] space-y-1">
            <p class="font-semibold text-[var(--v2-accent)]">{{ $t('settings.bangumi.tipsTitle') }}</p>
            <p>{{ $t('settings.bangumi.tip1Token') }} <a href="https://next.bgm.tv/demo/access-token" target="_blank" class="text-[var(--v2-accent)] hover:underline font-semibold">{{ $t('settings.bangumi.tip1Link') }}</a> {{ $t('settings.bangumi.tip1Suffix') }}</p>
            <p>{{ $t('settings.bangumi.tip2OAuth') }} <a href="https://bgm.tv/dev/app" target="_blank" class="text-[var(--v2-accent)] hover:underline font-semibold">{{ $t('settings.bangumi.tip2Link') }}</a> {{ $t('settings.bangumi.tip2Suffix') }}</p>
          </div>
        </div>

</template>
