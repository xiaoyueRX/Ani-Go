import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import { parseRuleState, serializeRuleState, dedupeTags } from '../utils/subscriptionRules'
import { isValidHttpUrl, useSubscriptionFormPreviews } from './useSubscriptionFormPreviews'

export function useSubscriptionFormState() {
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

  return {
    router,
    mode,
    titleCN,
    season,
    animeType,
    subgroupName,
    bangumiId,
    rssUrl,
    customPath,
    filterJson,
    excludedKeywords,
    allowedSubgroups,
    knownSubgroups,
    loading,
    error,
    rssSubgroups,
    rssPreviewing,
    rssPreviewError,
    rssPreview,
    organizePreview,
    organizePreviewLoading,
    subgroupSuggestions,
    handlePreviewRSS,
    scheduleOrganizePreview,
    loadSubgroups,
    selectSuggestedSubgroup,
    applyRoutePrefill,
    handleSubmit,
  }
}
