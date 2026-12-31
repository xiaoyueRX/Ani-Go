<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import SubscriptionRuleEditor from './v2/SubscriptionRuleEditor.vue'
import SubscriptionWashOverrideForm from './SubscriptionWashOverrideForm.vue'
import SubscriptionEditToggleCards from './subscription/SubscriptionEditToggleCards.vue'
import { useWashOverrideForm } from '../composables/useWashOverrideForm'

const { t } = useI18n()

const props = defineProps<{ sub: Record<string, any> }>()
const emit = defineEmits<{ save: [updated: Record<string, any>]; cancel: [] }>()

const titleCN = ref(props.sub.title_cn)
const titleEN = ref(props.sub.title_en || '')
const titleJP = ref(props.sub.title_jp || '')
const year = ref(props.sub.year)
const season = ref(props.sub.season)
const bangumiId = ref(props.sub.bangumi_id || '')
const subgroupName = ref(props.sub.subgroup_name || '')
const animeType = ref(props.sub.anime_type || '')
const totalEpisodes = ref(props.sub.total_episodes)
const completed = ref(props.sub.completed)
const customPath = ref(props.sub.custom_path || '')
const rssUrl = ref(props.sub.rss_url || '')
const filterJson = ref(props.sub.filter_json || '')
const excludedKeywords = ref(props.sub.excluded_keywords || '[]')
const skipBulkUpdate = ref(props.sub.skip_bulk_update || false)
const allowedSubgroups = ref(props.sub.allowed_subgroups || '[]')
const stallTimeoutHours = ref(props.sub.stall_timeout_hours || 0)
const titleError = ref('')
const stallTimeoutError = ref('')
const subgroupSuggestions = ref<string[]>([])

const {
  washEnabledMode, washDryRunMode, washMinScoreDelta, washCleanupPolicy,
  washCleanupDelayHours, washSubgroupOrder, buildWashPolicyJSON, initialWashSerialized,
} = useWashOverrideForm(props.sub.wash_policy_json)

onMounted(async () => {
  try {
    const { data } = await request.get<string[]>('/subgroups')
    if (Array.isArray(data)) subgroupSuggestions.value = data
  } catch { /* fallback to built-in subgroup suggestions offline */ }
})

const normNum = (v: unknown) => (v === '' || v === null || v === undefined ? 0 : (Number.isFinite(Number(v)) ? Number(v) : 0))

function handleSubmit() {
  titleError.value = ''; stallTimeoutError.value = ''
  const trimmedTitle = String(titleCN.value ?? '').trim()
  if (!trimmedTitle) { titleError.value = t('form.error.titleEmpty'); return }
  const stallVal = normNum(stallTimeoutHours.value)
  if (stallVal < 0) { stallTimeoutError.value = t('edit.error.stallTimeoutNegative'); return }
  const u: Record<string, any> = {}
  const yearVal = normNum(year.value), seasonVal = normNum(season.value), totalEpVal = normNum(totalEpisodes.value)
  if (trimmedTitle !== props.sub.title_cn) u.title_cn = trimmedTitle
  if (titleEN.value !== (props.sub.title_en || '')) u.title_en = titleEN.value
  if (titleJP.value !== (props.sub.title_jp || '')) u.title_jp = titleJP.value
  if (yearVal !== (props.sub.year || 0)) u.year = yearVal
  if (seasonVal !== (props.sub.season || 0)) u.season = seasonVal
  if (bangumiId.value !== (props.sub.bangumi_id || '')) u.bangumi_id = bangumiId.value
  if (subgroupName.value !== (props.sub.subgroup_name || '')) u.subgroup_name = subgroupName.value
  if (animeType.value !== (props.sub.anime_type || '')) u.anime_type = animeType.value
  if (totalEpVal !== (props.sub.total_episodes || 0)) u.total_episodes = totalEpVal
  if (completed.value !== props.sub.completed) u.completed = completed.value
  if (customPath.value !== (props.sub.custom_path || '')) u.custom_path = customPath.value
  if (rssUrl.value.trim() !== (props.sub.rss_url || '')) u.rss_url = rssUrl.value.trim()
  if (filterJson.value !== (props.sub.filter_json || '')) u.filter_json = filterJson.value
  if (excludedKeywords.value !== (props.sub.excluded_keywords || '[]')) u.excluded_keywords = excludedKeywords.value || '[]'
  if (skipBulkUpdate.value !== (props.sub.skip_bulk_update || false)) u.skip_bulk_update = skipBulkUpdate.value
  if (allowedSubgroups.value !== (props.sub.allowed_subgroups || '[]')) u.allowed_subgroups = allowedSubgroups.value || '[]'
  if (stallVal !== (props.sub.stall_timeout_hours || 0)) u.stall_timeout_hours = stallVal
  const nextWashJSON = buildWashPolicyJSON()
  if (nextWashJSON !== initialWashSerialized) u.wash_policy_json = nextWashJSON
  if (Object.keys(u).length === 0) { emit('cancel'); return }
  emit('save', u)
}
</script>

<template>
  <form @submit.prevent="handleSubmit" class="space-y-4">
    <div class="space-y-1.5">
      <label for="sub-edit-title-cn" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.primary') }}</label>
      <input id="sub-edit-title-cn" v-model="titleCN" type="text" class="v2-input" required />
      <p v-if="titleError" data-testid="title-error" class="text-xs text-red-400">{{ titleError }}</p>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
      <div class="space-y-1.5">
        <label for="sub-edit-title-en" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.aliasEn') }}</label>
        <input id="sub-edit-title-en" v-model="titleEN" type="text" class="v2-input" />
      </div>
      <div class="space-y-1.5">
        <label for="sub-edit-title-jp" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.aliasJp') }}</label>
        <input id="sub-edit-title-jp" v-model="titleJP" type="text" class="v2-input" />
      </div>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
      <div class="space-y-1.5">
        <label for="sub-edit-year" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.year') }}</label>
        <input id="sub-edit-year" v-model.number="year" type="number" class="v2-input font-mono" />
      </div>
      <div class="space-y-1.5">
        <label for="sub-edit-season" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.season') }}</label>
        <input id="sub-edit-season" v-model.number="season" type="number" class="v2-input font-mono" />
      </div>
      <div class="space-y-1.5">
        <label for="sub-edit-anime-type" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.classification') }}</label>
        <select id="sub-edit-anime-type" v-model="animeType" class="v2-input cursor-pointer">
          <option value="">{{ t('edit.select') }}</option>
          <option value="TV">{{ t('edit.types.tv') }}</option>
          <option value="剧场版">{{ t('edit.types.movie') }}</option>
          <option value="OVA">{{ t('edit.types.ova') }}</option>
          <option value="特别篇">{{ t('edit.types.special') }}</option>
        </select>
      </div>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
      <div class="space-y-1.5">
        <label for="sub-edit-subgroup" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.releaseGroup') }}</label>
        <input id="sub-edit-subgroup" v-model="subgroupName" type="text" list="edit-subgroup-suggestions" class="v2-input" />
        <datalist id="edit-subgroup-suggestions"><option v-for="sg in subgroupSuggestions" :key="sg" :value="sg" /></datalist>
      </div>
      <div class="space-y-1.5">
        <label for="sub-edit-bangumi-id" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.bangumiRef') }}</label>
        <input id="sub-edit-bangumi-id" v-model="bangumiId" type="text" class="v2-input font-mono" placeholder="ID: 123456" />
      </div>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
      <div class="space-y-1.5">
        <label for="sub-edit-total-episodes" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.totalEpisodes') }}</label>
        <input id="sub-edit-total-episodes" v-model.number="totalEpisodes" type="number" class="v2-input font-mono" />
      </div>
      <div class="space-y-1.5">
        <label for="sub-edit-stall-timeout" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.stallTimeoutHours') }}</label>
        <input id="sub-edit-stall-timeout" v-model.number="stallTimeoutHours" type="number" min="0" class="v2-input font-mono" :placeholder="t('edit.label.stallTimeoutPlaceholder')" />
        <p v-if="stallTimeoutError" data-testid="stall-timeout-error" class="text-xs text-red-400">{{ stallTimeoutError }}</p>
      </div>
    </div>
    <div class="space-y-1.5">
      <label for="sub-edit-rss-url" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.rssUrl') }}</label>
      <input id="sub-edit-rss-url" v-model="rssUrl" type="url" class="v2-input font-mono text-xs" :placeholder="t('edit.label.rssPlaceholder')" />
    </div>
    <div class="space-y-1.5">
      <label for="subscription-download-directory" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.pathOverride') }}</label>
      <input id="subscription-download-directory" v-model="customPath" type="text" class="v2-input font-mono text-xs" :placeholder="t('edit.label.defaultDownloadDirectory')" />
    </div>
    <div class="space-y-1.5">
      <span class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.rulesSection') }}</span>
      <SubscriptionRuleEditor v-model:filter-json="filterJson" v-model:excluded-keywords="excludedKeywords" v-model:allowed-subgroups="allowedSubgroups" :subgroup-suggestions="subgroupSuggestions" />
    </div>
    <SubscriptionWashOverrideForm
      v-model:wash-enabled-mode="washEnabledMode" v-model:wash-dry-run-mode="washDryRunMode"
      v-model:wash-min-score-delta="washMinScoreDelta" v-model:wash-cleanup-policy="washCleanupPolicy"
      v-model:wash-cleanup-delay-hours="washCleanupDelayHours" v-model:wash-subgroup-order="washSubgroupOrder"
    />
    <SubscriptionEditToggleCards v-model:completed="completed" v-model:skip-bulk-update="skipBulkUpdate" />
    <div class="flex justify-end gap-2.5 pt-2">
      <button type="button" class="v2-btn v2-btn-ghost px-5" @click="emit('cancel')">{{ t('edit.abandon') }}</button>
      <button type="submit" class="v2-btn v2-btn-primary px-6">{{ t('edit.commit') }}</button>
    </div>
  </form>
</template>
