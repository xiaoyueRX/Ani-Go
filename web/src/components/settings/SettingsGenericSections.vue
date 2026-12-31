<script setup lang="ts">
import { RefreshCw, Play, Eye, EyeOff } from 'lucide-vue-next'

export type SettingsContext = Record<string, any>

defineProps<{ ctx: SettingsContext }>()
</script>

<template>
  <!-- 通用配置分组渲染（paths, downloader, sources, mikan, bangumi, ai, notify, scheduler, backup） -->
  <template v-if="ctx.currentTabSections.length > 0">
    <div v-for="section in ctx.currentTabSections" :key="section.title" class="v2-panel p-5 sm:p-6 space-y-5">
      <div class="border-b border-[var(--v2-border)] pb-3">
        <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ section.title }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ section.desc }}</p>
      </div>

      <div class="grid gap-4">
        <div v-for="field in section.fields" :key="field.key" class="space-y-1.5">
          <!-- 布尔 Switch 行 -->
          <div v-if="field.type === 'switch'" class="v2-panel-muted p-3.5 flex items-center justify-between gap-4">
            <div class="min-w-0">
              <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ field.label }}</div>
              <p v-if="field.hint" class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ field.hint }}</p>
              <p class="text-[10px] font-mono text-[var(--v2-ink-subtle)] mt-0.5">
                {{ field.key }} = {{ ctx.isSwitchEnabled(field.key) ? 'true' : 'false' }}
              </p>
            </div>
            <button
              type="button"
              role="switch"
              class="v2-switch"
              :aria-checked="ctx.isSwitchEnabled(field.key)"
              :aria-label="field.label"
              @click="ctx.toggleSwitch(field.key)"
            >
              <span class="v2-switch-thumb"></span>
            </button>
          </div>

          <!-- 常规控件 -->
          <template v-else>
            <div class="flex items-center justify-between gap-2">
              <label class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1.5">
                <span>{{ field.label }}</span>
                <span v-if="ctx.isConfigured(field.key)" class="w-1.5 h-1.5 rounded-full bg-emerald-400"></span>
              </label>
              <button
                v-if="field.testChannel"
                type="button"
                class="text-xs font-semibold text-[var(--v2-accent)] hover:underline cursor-pointer bg-transparent border-0 p-0"
                @click="ctx.sendTestNotify(field.testChannel)"
              >
                {{ $t('settings.notify.sendTest') }}
              </button>
              <button
                v-if="field.testDownloader"
                type="button"
                class="text-xs font-semibold text-[var(--v2-accent)] hover:underline flex items-center gap-1 cursor-pointer bg-transparent border-0 p-0"
                :disabled="ctx.testingDownloaderKey === field.testDownloader"
                @click="ctx.testDownloader(field.testDownloader)"
              >
                <Play :size="11" />
                <span>{{ ctx.testingDownloaderKey === field.testDownloader ? $t('settings.testing') : $t('settings.testNow') }}</span>
              </button>
            </div>

            <select
              v-if="field.type === 'select'"
              :value="ctx.selectValue(field)"
              @change="(e: Event) => ctx.setVal(field.key, (e.target as HTMLSelectElement).value)"
              class="v2-input cursor-pointer"
            >
              <option v-for="opt in field.selectOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
            </select>

            <!-- AI 模型专用输入 + 拉取组合 -->
            <div v-else-if="field.key === 'AI_MODEL'" class="space-y-2">
              <div class="flex gap-2">
                <input
                  type="text"
                  :value="ctx.getVal(field.key)"
                  @input="(e: Event) => ctx.setVal(field.key, (e.target as HTMLInputElement).value)"
                  :placeholder="field.placeholder"
                  class="v2-input font-mono text-xs flex-1"
                />
                <button
                  type="button"
                  @click="ctx.fetchAIModels"
                  :disabled="ctx.modelLoading || !ctx.getVal('AI_ENDPOINT')"
                  class="v2-btn shrink-0"
                  :title="$t('settings.ai.fetchTooltip')"
                >
                  <RefreshCw :size="13" :class="{ 'animate-spin': ctx.modelLoading }" />
                  <span>{{ ctx.modelLoading ? $t('settings.ai.loadingModels') : $t('settings.ai.fetchModels') }}</span>
                </button>
              </div>
              <select
                v-if="ctx.modelOptions.length"
                :value="ctx.getVal('AI_MODEL')"
                @change="(e: Event) => ctx.setVal('AI_MODEL', (e.target as HTMLSelectElement).value)"
                class="v2-input font-mono text-xs cursor-pointer"
              >
                <option v-for="opt in ctx.modelOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
              </select>
            </div>

            <div v-else class="relative">
              <input
                :type="ctx.inputType(field)"
                :value="ctx.getVal(field.key)"
                @input="(e: Event) => ctx.setVal(field.key, (e.target as HTMLInputElement).value)"
                :placeholder="field.placeholder"
                autocomplete="off"
                class="v2-input font-mono text-xs pr-9"
              />
              <button
                v-if="field.type === 'password'"
                type="button"
                :aria-label="$t('common.togglePasswordVisibility')"
                @click="ctx.togglePassword(field.key)"
                class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
              >
                <EyeOff v-if="ctx.showPasswords.has(field.key)" :size="14" />
                <Eye v-else :size="14" />
              </button>
            </div>
            <p v-if="field.hint" class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">{{ field.hint }}</p>
          </template>
        </div>
      </div>
    </div>
  </template>
</template>
