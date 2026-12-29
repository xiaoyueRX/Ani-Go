<script setup lang="ts">
import { ref } from 'vue'
import { Check, Copy, Cpu, Eye, EyeOff, FileText, RefreshCw, Sparkles } from 'lucide-vue-next'
const props = defineProps<{ ctx: any }>()
const rawMcpCopied = ref(false)
let copyTimer: ReturnType<typeof setTimeout> | null = null
async function copyRawMcpJson() {
  const text = String(props.ctx.mcpClaudeConfigJson || '')
  try {
    if (navigator?.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    rawMcpCopied.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { rawMcpCopied.value = false }, 2000)
  } catch {
    rawMcpCopied.value = false
  }
}
</script>

<template>
        <!-- MCP Server 外部控制卡片 (AI 标签下) -->
        <div v-if="ctx.activeTab === 'ai'" class="v2-panel p-5 sm:p-6 space-y-5">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="flex items-center gap-3">
              <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Cpu :size="19" />
              </div>
              <div>
                <div class="flex items-center gap-2 flex-wrap">
                  <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.mcp.title') }}</h3>
                  <span class="v2-pill font-mono text-[10px]">SSE Protocol</span>
                </div>
                <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.mcp.desc') }}</p>
              </div>
            </div>

            <button
              type="button"
              @click="ctx.generateMCPToken"
              :disabled="ctx.mcpGeneratingToken"
              class="v2-btn v2-btn-sm shrink-0"
            >
              <RefreshCw v-if="ctx.mcpGeneratingToken" :size="13" class="animate-spin" />
              <Sparkles v-else :size="13" />
              <span>{{ ctx.mcpConfigured ? $t('settings.mcp.regenToken') : $t('settings.mcp.generateToken') }}</span>
            </button>
          </div>

          <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div class="space-y-1.5">
              <div class="flex items-center justify-between text-xs">
                <label class="font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.mcp.endpointLabel') }}</label>
                <span class="text-[10px] text-emerald-400 font-semibold">GET (SSE)</span>
              </div>
              <div class="flex gap-2">
                <input type="text" readonly :value="ctx.mcpEndpointUrl" class="v2-input font-mono text-xs flex-1" />
                <button type="button" @click="ctx.copyText(ctx.mcpEndpointUrl)" class="v2-btn px-3 shrink-0" :title="$t('settings.mcp.copyTooltip')" :aria-label="$t('settings.mcp.copyTooltip')">
                  <Copy :size="13" />
                </button>
              </div>
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between text-xs">
                <label class="font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.mcp.tokenLabel') }}</label>
                <span v-if="ctx.mcpConfigured" class="text-[10px] text-emerald-400 font-semibold">Bearer Auth</span>
                <span v-else class="text-[10px] text-amber-400 font-semibold">{{ $t('settings.mcp.notConfigured') }}</span>
              </div>
              <div class="flex gap-2">
                <input
                  :type="ctx.showMcpToken ? 'text' : 'password'"
                  readonly
                  :value="ctx.generatedMcpToken"
                  :placeholder="$t(ctx.mcpConfigured ? 'settings.mcp.tokenHidden' : 'settings.mcp.tokenPlaceholder')"
                  class="v2-input font-mono text-xs flex-1"
                />
                <button type="button" @click="ctx.showMcpToken = !ctx.showMcpToken" class="v2-btn px-3 shrink-0" :aria-label="$t('settings.mcp.toggleTokenVisibility')">
                  <EyeOff v-if="ctx.showMcpToken" :size="13" />
                  <Eye v-else :size="13" />
                </button>
                <button type="button" @click="ctx.copyText(ctx.generatedMcpToken)" :disabled="!ctx.generatedMcpToken" class="v2-btn px-3 shrink-0" :title="$t('settings.mcp.copyTooltip')" :aria-label="$t('settings.mcp.copyTooltip')">
                  <Copy :size="13" />
                </button>
              </div>
            </div>
          </div>

          <div class="v2-panel-muted p-4 space-y-2.5">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-xs font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
                <FileText :size="14" />
                <span>{{ $t('settings.mcp.clientConfigTitle') }}</span>
              </span>
              <div class="flex items-center gap-2">
                <button type="button" @click="ctx.copyClaudeConfig" :disabled="!ctx.generatedMcpToken" class="v2-btn v2-btn-primary v2-btn-sm">
                  <Copy :size="12" />
                  <span>{{ $t('settings.mcp.copyClaudeConfig') }}</span>
                </button>
                <button type="button" @click="ctx.copyCursorConfig" :disabled="!ctx.generatedMcpToken" class="v2-btn v2-btn-sm">
                  <Copy :size="12" />
                  <span>{{ $t('settings.mcp.copyCursorConfig') }}</span>
                </button>
              </div>
            </div>
            <div class="relative group">
              <button
                type="button"
                @click="copyRawMcpJson"
                class="absolute top-2 right-2 z-10 px-2.5 py-1 rounded-md text-[11px] font-semibold bg-zinc-800/90 hover:bg-zinc-700 text-zinc-100 border border-zinc-700/80 flex items-center gap-1 transition-colors cursor-pointer"
                :aria-label="$t('settings.p4.copyRawMcp')"
              >
                <Check v-if="rawMcpCopied" :size="12" class="text-emerald-400" />
                <Copy v-else :size="12" />
                <span>{{ rawMcpCopied ? $t('settings.p4.copied') : $t('settings.p4.copyRawMcp') }}</span>
              </button>
              <pre class="text-[11px] font-mono bg-[#09090b] text-zinc-200 p-3 pr-24 rounded-lg overflow-x-auto select-all border border-[var(--v2-border)]">{{ ctx.mcpClaudeConfigJson }}</pre>
            </div>
            <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.mcp.clientConfigHint') }}</p>
          </div>
        </div>

</template>
