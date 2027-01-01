import { ref, type Ref } from 'vue'
import type { Router } from 'vue-router'
import request from '../utils/request'
import { evaluateSubgroupSubmission, resolveMikanSelectionPayload } from '../utils/subscriptionRules'
import type { ScheduleTorrentItem } from './useScheduleData'

export interface BangumiEpisode {
  number: number
  title: string
}

export interface BangumiAnime {
  id: string
  title_cn: string
  year: number
  total_eps: number
  description: string
  cover_url: string
}

export interface MikanGroupOption {
  name: string
  rss_url: string
}

export interface UseScheduleModalOptions<T extends ScheduleTorrentItem> {
  t: (key: string, params?: Record<string, any>) => string
  router: Router
  isAuthenticated: Ref<boolean>
  defaultSubgroups: Ref<string[]>
  subscribedIds: Ref<Record<string, string | boolean>>
  currentSubgroupSet: Ref<Set<string>>
  customSubgroupInput: Ref<string>
  defaultSubgroupPickerOpen: Ref<boolean>
  resolveSubscribedId: (item: T) => string | number | null
  registerSubId: (id: number | undefined, keys: Array<string | undefined>) => void
}

export function useScheduleModal<T extends ScheduleTorrentItem>(opts: UseScheduleModalOptions<T>) {
  const {
    t,
    router,
    isAuthenticated,
    defaultSubgroups,
    subscribedIds,
    currentSubgroupSet,
    customSubgroupInput,
    defaultSubgroupPickerOpen,
    resolveSubscribedId,
    registerSubId,
  } = opts

  const selectedItem = ref<T | null>(null) as Ref<T | null>
  const selectedMetadata = ref<{ anime: BangumiAnime; episodes: BangumiEpisode[]; episodes_error?: string } | null>(null)
  const metaLoading = ref(false)
  const metaError = ref('')
  const modalGroups = ref<MikanGroupOption[]>([])
  const modalGroupsLoading = ref(false)
  const modalGroupsError = ref('')
  const modalSelectedSubgroups = ref<Set<string>>(new Set())
  const modalSubscribing = ref(false)
  const modalSubError = ref('')
  const subgroupPromptMode = ref<'missing_default' | 'no_selection' | null>(null)
  const highlightSubgroupList = ref(false)
  let modalGroupsController: AbortController | null = null

  function abortModalGroups() {
    modalGroupsController?.abort()
    modalGroupsController = null
  }

  async function handleItemClick(item: T) {
    const subId = resolveSubscribedId(item)
    if (subId) {
      router.push(`/subscriptions/${subId}`)
      return
    }
    abortModalGroups()
    selectedItem.value = item
    modalGroups.value = []
    modalGroupsError.value = ''
    metaError.value = ''
    modalSubError.value = ''
    modalSelectedSubgroups.value = new Set()
    modalSubscribing.value = false
    subgroupPromptMode.value = null
    highlightSubgroupList.value = false

    if (item.bangumi_id) {
      metaLoading.value = true
      metaError.value = ''
      selectedMetadata.value = null
      const tasks: Promise<void>[] = []

      tasks.push((async () => {
        try {
          const { data } = await request.get(`/bangumi/subject/${item.bangumi_id}`)
          selectedMetadata.value = data
        } catch (e: any) {
          const msg = e?.response?.data?.error || t('schedule.modal.metadataFailed')
          metaError.value = msg
          console.error('Failed to fetch bangumi metadata:', e)
          window.showToast?.(msg, 'error')
        } finally {
          metaLoading.value = false
        }
      })())

      const isMikanSource = (item.source || '').trim().toLowerCase() === 'mikan'
      if (isMikanSource && isAuthenticated.value) {
        modalGroupsLoading.value = true
        const controller = new AbortController()
        modalGroupsController = controller
        tasks.push((async () => {
          try {
            const { data } = await request.get(`/mikan/groups?mikan_id=${encodeURIComponent(item.bangumi_id)}`, {
              signal: controller.signal,
              timeout: 15000,
            })
            if (controller.signal.aborted) return
            modalGroups.value = Array.isArray(data) ? data : []
          } catch (e: any) {
            if (e?.name === 'CanceledError' || e?.code === 'ERR_CANCELED') return
            const status = e?.response?.status
            const serverError = typeof e?.response?.data?.error === 'string' ? e.response.data.error.trim() : ''
            modalGroupsError.value = status === 404
              ? (serverError || t('schedule.modal.groupsNotFound'))
              : (serverError || t('schedule.modal.groupsFailed'))
          } finally {
            if (!controller.signal.aborted) modalGroupsLoading.value = false
          }
        })())
      } else {
        modalGroupsLoading.value = false
      }
      await Promise.all(tasks)
    } else {
      modalGroupsLoading.value = false
    }
  }

  function toggleModalSubgroup(name: string) {
    const next = new Set(modalSelectedSubgroups.value)
    if (next.has(name)) next.delete(name)
    else next.add(name)
    modalSelectedSubgroups.value = next
  }

  function focusModalSubgroupList() {
    subgroupPromptMode.value = null
    highlightSubgroupList.value = true
  }

  function openDefaultSubgroupEditor() {
    subgroupPromptMode.value = null
    currentSubgroupSet.value = new Set(defaultSubgroups.value)
    customSubgroupInput.value = ''
    defaultSubgroupPickerOpen.value = true
  }

  async function subscribeFromModal(options?: { allowUnrestricted?: boolean }) {
    const item = selectedItem.value
    if (!item || modalSubscribing.value) return

    const picked = Array.from(modalSelectedSubgroups.value)
    const isMikan = item.source === 'Mikan'
    const hasLiveGroupList = isMikan && modalGroups.value.length > 0
    const decision = evaluateSubgroupSubmission({
      selectedNames: picked,
      defaultSubgroups: defaultSubgroups.value,
      availableGroups: modalGroups.value,
      hasLiveGroupList,
      allowUnrestricted: options?.allowUnrestricted,
    })

    if (decision.action !== 'submit') {
      subgroupPromptMode.value = decision.action === 'prompt_missing_default' ? 'missing_default' : 'no_selection'
      return
    }

    subgroupPromptMode.value = null
    modalSubscribing.value = true
    modalSubError.value = ''

    const mikanPayload = isMikan ? resolveMikanSelectionPayload(modalGroups.value, decision.groups) : null
    const subgroupName = isMikan
      ? mikanPayload?.subgroup_name
      : (decision.groups.length === 1 ? decision.groups[0] : (decision.groups.length > 1 ? '' : undefined))
    const subgroupNames = isMikan ? mikanPayload?.subgroup_names : (decision.groups.length ? decision.groups : undefined)
    const allowedSubgroups = isMikan ? mikanPayload?.allowed_subgroups : (decision.groups.length ? decision.groups : undefined)
    const rssUrl = isMikan ? (mikanPayload?.rss_url || undefined) : undefined

    try {
      const title = selectedMetadata.value?.anime?.title_cn?.trim() || item.title
      const { data } = await request.post<{ id?: number }>('/subscriptions', {
        title_cn: title,
        bangumi_id: isMikan ? undefined : item.bangumi_id || undefined,
        mikan_id: isMikan ? item.bangumi_id || undefined : undefined,
        metadata_id: item.source === 'BGM.tv' ? item.bangumi_id : undefined,
        metadata_provider: item.source === 'BGM.tv' ? 'BGM.tv' : undefined,
        cover_url: item.cover_url || '',
        rss_url: rssUrl,
        subgroup_name: subgroupName,
        subgroup_names: subgroupNames,
        allowed_subgroups: allowedSubgroups,
      })
      registerSubId(data?.id, [item.bangumi_id, item.title, title])
      if (item.bangumi_id) {
        subscribedIds.value = { ...subscribedIds.value, [item.bangumi_id]: true }
      }
      if (decision.usedDefaults && decision.groups.length > 0) {
        window.showToast?.(t('schedule.modal.subscribeSuccessDefault', { title, groups: decision.groups.join('、') }), 'success')
      } else {
        window.showToast?.(t('schedule.modal.subscribeSuccess', { title }), 'success')
      }
    } catch (e: any) {
      modalSubError.value = e?.response?.data?.error || t('schedule.modal.subscribeFailed')
    } finally {
      modalSubscribing.value = false
    }
  }

  function openCustomFormFromModal() {
    const item = selectedItem.value
    if (!item) return
    const title = selectedMetadata.value?.anime?.title_cn?.trim() || item.title
    const picked = Array.from(modalSelectedSubgroups.value)
    selectedItem.value = null
    router.push({
      path: '/subscriptions/new',
      query: { title, subgroup: picked[0] || undefined, bangumi_id: item.bangumi_id || undefined },
    })
  }

  return {
    selectedItem,
    selectedMetadata,
    metaLoading,
    metaError,
    modalGroups,
    modalGroupsLoading,
    modalGroupsError,
    modalSelectedSubgroups,
    modalSubscribing,
    modalSubError,
    subgroupPromptMode,
    highlightSubgroupList,
    abortModalGroups,
    handleItemClick,
    toggleModalSubgroup,
    focusModalSubgroupList,
    openDefaultSubgroupEditor,
    subscribeFromModal,
    openCustomFormFromModal,
  }
}
