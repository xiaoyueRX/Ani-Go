<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ShieldAlert, ShieldCheck, KeyRound } from 'lucide-vue-next'
import type { SourceHealthStats } from './cacheStatsFormat'

const { t } = useI18n()

defineProps<{
  sourceHealth: SourceHealthStats
}>()
</script>

<template>
  <div
    data-testid="cache-stats-source-health"
    class="flex flex-wrap items-center gap-2"
  >
    <span
      v-if="sourceHealth.animetosho_cooldown_active"
      data-testid="cache-stats-cooldown-active"
      class="inline-flex items-center gap-1.5 rounded-full border border-amber-500/35 bg-amber-500/15 px-3 py-1 text-[11px] font-medium text-amber-400"
    >
      <ShieldAlert :size="13" class="shrink-0" />
      <span class="min-w-0 break-words">
        {{
          t('cacheStats.sourceHealthActive', {
            sec: sourceHealth.animetosho_cooldown_remaining_sec,
            skipped: sourceHealth.animetosho_cooldown_skipped,
          })
        }}
      </span>
    </span>
    <span
      v-else
      data-testid="cache-stats-cooldown-idle"
      class="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-3 py-1 text-[11px] font-medium text-emerald-400"
    >
      <ShieldCheck :size="13" class="shrink-0" />
      <span class="min-w-0 break-words">
        {{
          t('cacheStats.sourceHealthIdle', {
            skipped: sourceHealth.animetosho_cooldown_skipped,
          })
        }}
      </span>
    </span>

    <span
      v-if="sourceHealth.acgrip_cooldown_active"
      data-testid="cache-stats-acgrip-cooldown"
      class="inline-flex items-center gap-1.5 rounded-full border border-amber-500/35 bg-amber-500/15 px-3 py-1 text-[11px] font-medium text-amber-400"
    >
      <ShieldAlert :size="13" class="shrink-0" />
      <span class="min-w-0 break-words">
        {{
          t('cacheStats.acgripCooldownActive', {
            sec: sourceHealth.acgrip_cooldown_remaining_sec ?? 0,
            skipped: sourceHealth.acgrip_cooldown_skipped ?? 0,
          })
        }}
      </span>
    </span>

    <span
      v-if="sourceHealth.bgm_auth_cooldown_active"
      data-testid="cache-stats-bgm-auth-cooldown"
      class="inline-flex items-center gap-1.5 rounded-full border border-red-500/35 bg-red-500/15 px-3 py-1 text-[11px] font-medium text-red-400"
    >
      <KeyRound :size="13" class="shrink-0" />
      <span class="min-w-0 break-words">
        {{
          t('cacheStats.bgmAuthCooldownActive', {
            sec: sourceHealth.bgm_auth_cooldown_remaining_sec ?? 0,
          })
        }}
      </span>
    </span>

    <span
      v-if="sourceHealth.qb_list_cooldown_active"
      data-testid="cache-stats-qb-list-cooldown"
      class="inline-flex items-center gap-1.5 rounded-full border border-amber-500/35 bg-amber-500/15 px-3 py-1 text-[11px] font-medium text-amber-400"
    >
      <ShieldAlert :size="13" class="shrink-0" />
      <span class="min-w-0 break-words">
        {{
          t('cacheStats.qbListCooldownActive', {
            sec: sourceHealth.qb_list_cooldown_remaining_sec ?? 0,
            skipped: sourceHealth.qb_list_cooldown_skipped ?? 0,
          })
        }}
      </span>
    </span>

    <span
      v-if="(sourceHealth.qb_session_rebuild_count ?? 0) > 0"
      data-testid="cache-stats-qb-session-rebuilds"
      class="inline-flex items-center gap-1.5 rounded-full border border-amber-500/35 bg-amber-500/15 px-3 py-1 text-[11px] font-medium text-amber-400"
    >
      <ShieldAlert :size="13" class="shrink-0" />
      <span class="min-w-0 break-words">
        {{
          t('cacheStats.qbSessionRebuildCount', {
            count: sourceHealth.qb_session_rebuild_count ?? 0,
          })
        }}
      </span>
    </span>
  </div>
</template>
