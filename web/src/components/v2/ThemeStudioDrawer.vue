<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Palette, X, Sun, Moon, Sparkles, Upload } from 'lucide-vue-next'
import request from '../../utils/request'
import { useTheme } from '../../composables/useTheme'
import { useFocusTrap } from '../../composables/useFocusTrap'
import ThemePackCard from './ThemePackCard.vue'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const router = useRouter()
const panelRef = ref<HTMLElement | null>(null)
const {
  allThemes,
  activePack,
  activeStyle,
  activePackId,
  activeStyleId,
  isDark,
  selectTheme,
  toggleTheme,
  getServerSettingsPayload,
} = useTheme()

useFocusTrap(panelRef, {
  active: () => props.open,
  onEscape: () => emit('close'),
})

async function persistServerTheme() {
  if (!localStorage.getItem('token')) return
  try {
    await request.put('/settings', { settings: getServerSettingsPayload() })
  } catch {
    // 忽略未登录或临时网络异常，本地偏好已立即生效
  }
}

function handlePickStyle(packId: string, styleId: string) {
  selectTheme(packId, styleId)
  void persistServerTheme()
}

function handleQuickToggleMode() {
  toggleTheme()
  void persistServerTheme()
}

function goManageThemes() {
  emit('close')
  router.push('/settings?tab=appearance')
}
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="open" class="fixed inset-0 z-[125] flex justify-end">
        <div class="fixed inset-0 bg-black/60 backdrop-blur-xs" @click="emit('close')"></div>

        <aside
          ref="panelRef"
          role="dialog"
          aria-modal="true"
          :aria-label="$t('themeStudio.title')"
          class="relative z-10 w-full max-w-md h-full bg-[var(--v2-surface)] border-l border-[var(--v2-border-strong)] shadow-2xl flex flex-col"
        >
          <!-- 抽屉头部 -->
          <div class="px-5 py-4 border-b border-[var(--v2-border)] flex items-center justify-between gap-3 shrink-0">
            <div class="flex items-center gap-2.5 min-w-0">
              <div class="w-9 h-9 rounded-xl bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Palette :size="18" />
              </div>
              <div class="min-w-0">
                <h2 class="text-sm font-bold text-[var(--v2-ink)] truncate">
                  {{ $t('themeStudio.title') }}
                </h2>
                <p class="text-[11px] text-[var(--v2-ink-muted)] truncate">
                  {{ activePack.nameKey ? $t(activePack.nameKey) : activePack.name }} · {{ activeStyle.nameKey ? $t(activeStyle.nameKey) : activeStyle.name }}
                </p>
              </div>
            </div>

            <div class="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                class="v2-btn v2-btn-sm"
                :title="isDark ? $t('themeStudio.switchToLight') : $t('themeStudio.switchToDark')"
                @click="handleQuickToggleMode"
              >
                <Sun v-if="isDark" :size="13" />
                <Moon v-else :size="13" />
                <span>{{ isDark ? $t('themeStudio.lightShort') : $t('themeStudio.darkShort') }}</span>
              </button>
              <button
                type="button"
                class="w-8 h-8 rounded-lg flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)] cursor-pointer"
                :aria-label="$t('common.close')"
                @click="emit('close')"
              >
                <X :size="16" />
              </button>
            </div>
          </div>

          <!-- 主题与多色彩风格列表 -->
          <div class="flex-1 overflow-y-auto p-4 space-y-4">
            <ThemePackCard
              v-for="pack in allThemes"
              :key="pack.id"
              :pack="pack"
              :active-pack-id="activePackId"
              :active-style-id="activeStyleId"
              :show-actions="false"
              @select-style="handlePickStyle"
            />
          </div>

          <!-- 底部跳转至设置页第三方工坊 -->
          <div class="p-4 border-t border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60 shrink-0">
            <button
              type="button"
              class="v2-btn v2-btn-primary w-full"
              @click="goManageThemes"
            >
              <Upload :size="14" />
              <span>{{ $t('themeStudio.manageThirdParty') }}</span>
              <Sparkles :size="13" />
            </button>
          </div>
        </aside>
      </div>
    </Transition>
  </Teleport>
</template>
