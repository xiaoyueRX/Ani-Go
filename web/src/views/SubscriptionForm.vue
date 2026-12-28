<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import { parseRuleState, serializeRuleState, dedupeTags } from '../utils/subscriptionRules'
import { isValidHttpUrl, useSubscriptionFormPreviews } from '../composables/useSubscriptionFormPreviews'
import SubscriptionRuleEditor from '../components/v2/SubscriptionRuleEditor.vue'
import SubscriptionRssPreviewPanel from '../components/subscription/SubscriptionRssPreviewPanel.vue'
import { ChevronLeft, Plus, AlertTriangle, X, LayoutGrid, Rss, FolderOutput, FileEdit } from 'lucide-vue-next'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const mode = ref<'manual' | 'rss'>('manual')
const titleCN = ref('')
const season = ref<number>(1)
const animeType = ref('TV')
const subgroupName = ref('')
const bangumiId = ref('')
const rssUrl = ref('')
const customPath = ref('')
const filterJson = ref('')
const excludedKeywords = ref('[]')
const allowedSubgroups = ref('[]')
const knownSubgroups = ref<string[]>([])
const loading = ref(false)
const error = ref('')

const {
  rssSubgroups, rssPreviewing, rssPreviewError, rssPreview,
  organizePreview, organizePreviewLoading, handlePreviewRSS, scheduleOrganizePreview,
} = useSubscriptionFormPreviews({
  titleCN, season, animeType, subgroupName, rssUrl,
  filterJson, excludedKeywords, allowedSubgroups, t,
})

const subgroupSuggestions = computed(() =>
  dedupeTags([...rssSubgroups.value, ...knownSubgroups.value, subgroupName.value])
)

async function loadSubgroups() {
  try {
    const { data } = await request.get<string[]>('/subgroups')
    if (Array.isArray(data)) knownSubgroups.value = dedupeTags(data)
  } catch { /* non-blocking */ }
}

function selectSuggestedSubgroup(group: string) {
  subgroupName.value = group
  const state = parseRuleState(filterJson.value, excludedKeywords.value, allowedSubgroups.value)
  state.allowedSubgroups = dedupeTags([...state.allowedSubgroups, group])
  const out = serializeRuleState(state)
  filterJson.value = out.filter_json
  excludedKeywords.value = out.excluded_keywords
  allowedSubgroups.value = out.allowed_subgroups
}

function applyRoutePrefill() {
  const q = route.query || {}
  const str = (v: unknown) => (typeof v === 'string' ? v.trim() : '')
  if (str(q.title)) titleCN.value = str(q.title)
  if (str(q.subgroup)) subgroupName.value = str(q.subgroup)
  if (str(q.bangumi_id)) bangumiId.value = str(q.bangumi_id)
  if (str(q.type)) animeType.value = str(q.type)
  if (str(q.season)) {
    const parsed = Number.parseInt(str(q.season), 10)
    if (Number.isFinite(parsed) && parsed >= 0) season.value = parsed
  }
  if (str(q.rss)) {
    rssUrl.value = str(q.rss)
    if (!titleCN.value) {
      mode.value = 'rss'
      if (isValidHttpUrl(rssUrl.value)) void handlePreviewRSS()
    }
  }
}

async function handleSubmit() {
  if (!titleCN.value.trim()) {
    error.value = t('form.error.titleEmpty')
    return
  }
  if (rssUrl.value.trim() && !isValidHttpUrl(rssUrl.value)) {
    error.value = t('form.rss.invalidUrl')
    return
  }
  loading.value = true
  error.value = ''
  try {
    const rule = parseRuleState(filterJson.value, excludedKeywords.value, allowedSubgroups.value)
    const { data } = await request.post('/subscriptions', {
      title_cn: titleCN.value.trim(),
      season: Number.isFinite(season.value) && season.value >= 0 ? Math.floor(season.value) : 1,
      anime_type: animeType.value,
      bangumi_id: bangumiId.value.trim(),
      subgroup_name: subgroupName.value.trim(),
      rss_url: rssUrl.value.trim(),
      filter_json: filterJson.value.trim(),
      excluded_keywords: excludedKeywords.value,
      allowed_subgroups: rule.allowedSubgroups,
      custom_path: customPath.value.trim(),
    })
    window.showToast?.(t('form.createSuccess'), 'success')
    router.push(data?.id ? `/subscriptions/${data.id}` : '/subscriptions')
  } catch (e: any) {
    error.value = e?.response?.data?.error || t('form.error.createFailed')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  applyRoutePrefill()
  void loadSubgroups()
  if (titleCN.value.trim()) scheduleOrganizePreview()
})
</script>

<template>
  <div class="max-w-3xl mx-auto space-y-5 pb-16">
    <section class="v2-panel p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div class="min-w-0">
        <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('form.title') }}</h1>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('form.subtitle') }}</p>
      </div>
      <div class="flex items-center gap-2 shrink-0 flex-wrap">
        <div class="inline-flex rounded-xl p-1 bg-[var(--v2-surface-2)] border border-[var(--v2-border)]">
          <button type="button" class="px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition-colors" :class="mode === 'manual' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-sm' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'" @click="mode = 'manual'">
            <FileEdit :size="13" /><span>{{ $t('form.mode.manual') }}</span>
          </button>
          <button type="button" class="px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition-colors" :class="mode === 'rss' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-sm' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'" @click="mode = 'rss'">
            <Rss :size="13" /><span>{{ $t('form.mode.rss') }}</span>
          </button>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="router.push('/subscriptions')">
          <ChevronLeft :size="15" /><span>{{ $t('common.back') }}</span>
        </button>
      </div>
    </section>

    <SubscriptionRssPreviewPanel
      v-if="mode === 'rss'"
      :rss-url="rssUrl"
      :rss-previewing="rssPreviewing"
      :rss-preview-error="rssPreviewError"
      :rss-preview="rssPreview"
      :rss-subgroups="rssSubgroups"
      :subgroup-name="subgroupName"
      @update:rss-url="rssUrl = $event"
      @preview="handlePreviewRSS"
      @select-subgroup="selectSuggestedSubgroup"
    />

    <section class="v2-panel p-5 sm:p-6">
      <div v-if="error" role="alert" class="mb-5 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 px-4 py-3 flex items-center gap-3 text-xs">
        <AlertTriangle :size="17" class="shrink-0" />
        <div class="flex-1 min-w-0">
          <p class="font-bold">{{ $t('form.error.title') }}</p>
          <p class="opacity-85 mt-0.5">{{ error }}</p>
        </div>
        <button type="button" class="p-1 hover:bg-red-500/15 rounded" @click="error = ''"><X :size="14" /></button>
      </div>

      <form @submit.prevent="handleSubmit" class="space-y-5">
        <div class="grid grid-cols-1 sm:grid-cols-12 gap-4">
          <div class="sm:col-span-6 space-y-1.5">
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.title') }}</label>
            <div class="relative">
              <LayoutGrid :size="15" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
              <input v-model="titleCN" type="text" class="v2-input pl-9" :placeholder="$t('form.placeholder.title')" required />
            </div>
          </div>
          <div class="sm:col-span-3 space-y-1.5">
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.season') }}</label>
            <input v-model.number="season" type="number" min="0" max="99" class="v2-input font-mono" />
          </div>
          <div class="sm:col-span-3 space-y-1.5">
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.type') }}</label>
            <!-- 后端数据库与进度计算依赖中文 anime_type 契约（见 internal/database/progress.go、movie_progress.go），保留中文 value 以兼容既有接口 -->
            <select v-model="animeType" class="select select-bordered w-full text-xs">
              <option value="TV">{{ $t('edit.types.tv') }}</option>
              <option value="剧场版">{{ $t('edit.types.movie') }}</option>
              <option value="OVA">{{ $t('edit.types.ova') }}</option>
              <option value="特别篇">{{ $t('edit.types.special') }}</option>
            </select>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div class="space-y-1.5">
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.subgroup') }}</label>
            <input v-model="subgroupName" type="text" list="form-known-subgroups" class="v2-input" :placeholder="$t('form.placeholder.subgroup')" />
            <datalist id="form-known-subgroups">
              <option v-for="sg in subgroupSuggestions" :key="sg" :value="sg" />
            </datalist>
          </div>
          <div class="space-y-1.5">
            <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.bangumiId') }}</label>
            <input v-model="bangumiId" type="text" class="v2-input font-mono" :placeholder="$t('form.placeholder.bangumiId')" />
          </div>
        </div>

        <div v-if="mode === 'manual'" class="space-y-1.5">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.rssUrl') }}</label>
          <div class="flex gap-2">
            <input v-model="rssUrl" type="url" class="v2-input flex-1 font-mono text-xs" :placeholder="$t('form.rss.placeholder')" />
            <button v-if="rssUrl.trim()" type="button" class="v2-btn v2-btn-sm shrink-0" :disabled="rssPreviewing" @click="handlePreviewRSS">
              {{ rssPreviewing ? $t('form.rss.parsing') : $t('form.rss.parseBtn') }}
            </button>
          </div>
        </div>

        <div class="space-y-1.5">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.path') }}</label>
          <input v-model="customPath" type="text" class="v2-input font-mono text-xs" :placeholder="$t('form.placeholder.path')" />
        </div>

        <div class="space-y-2 pt-1 border-t border-[var(--v2-border)]">
          <div class="flex items-center justify-between">
            <span class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.rules') }}</span>
            <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('form.label.rulesHint') }}</span>
          </div>
          <SubscriptionRuleEditor
            :filter-json="filterJson"
            :excluded-keywords="excludedKeywords"
            :allowed-subgroups="allowedSubgroups"
            :subgroup-suggestions="subgroupSuggestions"
            @update:filter-json="filterJson = $event"
            @update:excluded-keywords="excludedKeywords = $event"
            @update:allowed-subgroups="allowedSubgroups = $event"
          />
        </div>

        <div v-if="organizePreview || organizePreviewLoading" class="rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] px-3.5 py-2.5 space-y-1.5">
          <div class="flex items-center justify-between gap-2 text-[11px] font-semibold text-[var(--v2-ink-muted)]">
            <span class="flex items-center gap-1.5"><FolderOutput :size="13" class="text-[var(--v2-accent)]" /><span>{{ $t('form.organizePreview.title') }}</span></span>
            <span v-if="organizePreviewLoading" class="text-[var(--v2-ink-subtle)]">{{ $t('form.organizePreview.loading') }}</span>
          </div>
          <div v-if="organizePreviewLoading" data-testid="organize-preview-skeleton" class="h-4 w-3/4 rounded bg-[var(--v2-surface)] animate-pulse"></div>
          <p v-else-if="organizePreview?.final_path" class="text-xs font-mono text-[var(--v2-ink)] break-all">{{ organizePreview.final_path }}</p>
        </div>

        <div class="pt-2 flex justify-end gap-2">
          <button type="button" class="v2-btn v2-btn-ghost" @click="router.push('/subscriptions')">{{ $t('common.cancel') }}</button>
          <button type="submit" class="v2-btn v2-btn-primary px-6" :disabled="loading">
            <span v-if="loading" class="loading loading-spinner loading-xs"></span>
            <template v-else><Plus :size="15" /><span>{{ $t('form.submit') }}</span></template>
          </button>
        </div>
      </form>
    </section>
  </div>
</template>
