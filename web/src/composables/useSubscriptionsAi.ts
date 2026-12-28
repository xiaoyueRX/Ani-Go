import { ref } from 'vue'
import type { Router } from 'vue-router'
import request from '../utils/request'

export interface UseSubscriptionsAiOptions {
  router: Router
  t: (key: string, params?: Record<string, unknown>) => string
  onSubscribed: () => Promise<void>
}

export function useSubscriptionsAi({ router, t, onSubscribed }: UseSubscriptionsAiOptions) {
  const aiDrawerOpen = ref(false)
  const aiInput = ref('')
  const aiParsing = ref(false)
  const aiResult = ref<any | null>(null)
  const aiSubscribing = ref(false)

  async function parseAiTask() {
    if (!aiInput.value.trim()) return
    aiParsing.value = true
    aiResult.value = null
    try {
      const { data } = await request.post('/parse', { input: aiInput.value.trim() })
      aiResult.value = data
    } catch (e: any) {
      window.showToast(e.response?.data?.error || t('subsP10.parseInputFailed'), 'error')
    } finally {
      aiParsing.value = false
    }
  }

  async function applyAiSubscribe() {
    if (!aiResult.value || !aiResult.value.title) return
    aiSubscribing.value = true
    try {
      const payload: any = {
        title_cn: aiResult.value.title,
        season: aiResult.value.season || 1,
        source_name: 'Mikan',
      }
      if (aiResult.value.subgroup_pref) {
        payload.subgroup_name = aiResult.value.subgroup_pref
        payload.allowed_subgroups = [aiResult.value.subgroup_pref]
      }
      await request.post('/subscriptions', payload)
      window.showToast(t('subs.quickSubscribeSuccess'), 'success')
      aiResult.value = null
      aiInput.value = ''
      await onSubscribed()
    } catch (e: any) {
      window.showToast(e.response?.data?.error || t('subs.error.op'), 'error')
    } finally {
      aiSubscribing.value = false
    }
  }

  function adjustAiRules() {
    if (!aiResult.value) return
    router.push({
      path: '/subscriptions/new',
      query: {
        title: aiResult.value.title || '',
        season: String(aiResult.value.season || 1),
        subgroup: aiResult.value.subgroup_pref || undefined,
      },
    })
  }

  return {
    aiDrawerOpen,
    aiInput,
    aiParsing,
    aiResult,
    aiSubscribing,
    parseAiTask,
    applyAiSubscribe,
    adjustAiRules,
  }
}
