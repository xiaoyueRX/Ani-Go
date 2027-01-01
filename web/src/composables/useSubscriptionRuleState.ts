import { nextTick, ref, watch } from 'vue'
import {
  parseRuleState,
  serializeRuleState,
  dedupeTags,
} from '../utils/subscriptionRules'

export interface SubscriptionRuleProps {
  filterJson?: string
  excludedKeywords?: string
  allowedSubgroups?: string
}

export type RuleTagTarget = 'include' | 'exclude' | 'subgroup'

export function useSubscriptionRuleState(
  props: SubscriptionRuleProps,
  emit: {
    (e: 'update:filterJson', value: string): void
    (e: 'update:excludedKeywords', value: string): void
    (e: 'update:allowedSubgroups', value: string): void
  },
  t: (key: string) => string,
) {
  const ruleState = ref(parseRuleState(props.filterJson, props.excludedKeywords, props.allowedSubgroups))
  const rawFilterJson = ref(props.filterJson || '')
  const rawExcludedJson = ref(props.excludedKeywords || '[]')
  const rawSubgroupsJson = ref(props.allowedSubgroups || '[]')
  const jsonError = ref('')

  const includeInput = ref('')
  const excludeInput = ref('')
  const subgroupInput = ref('')

  let internalSync = false

  function emitAllFromState() {
    const out = serializeRuleState(ruleState.value)
    internalSync = true
    rawFilterJson.value = out.filter_json
    rawExcludedJson.value = out.excluded_keywords
    rawSubgroupsJson.value = out.allowed_subgroups
    jsonError.value = ''
    emit('update:filterJson', out.filter_json)
    emit('update:excludedKeywords', out.excluded_keywords)
    emit('update:allowedSubgroups', out.allowed_subgroups)
    void nextTick(() => { internalSync = false })
  }

  watch(
    () => [props.filterJson, props.excludedKeywords, props.allowedSubgroups] as const,
    ([fj, ek, as]) => {
      if (internalSync) return
      ruleState.value = parseRuleState(fj, ek, as)
      rawFilterJson.value = fj || ''
      rawExcludedJson.value = ek || '[]'
      rawSubgroupsJson.value = as || '[]'
    },
  )

  function setResolution(val: string) {
    ruleState.value.resolution = val
    emitAllFromState()
  }

  function addTag(target: RuleTagTarget, raw: string) {
    const clean = raw.trim()
    if (!clean) return
    if (target === 'include') {
      ruleState.value.includeKeywords = dedupeTags([...ruleState.value.includeKeywords, clean])
      includeInput.value = ''
    } else if (target === 'exclude') {
      ruleState.value.excludeKeywords = dedupeTags([...ruleState.value.excludeKeywords, clean])
      excludeInput.value = ''
    } else {
      ruleState.value.allowedSubgroups = dedupeTags([...ruleState.value.allowedSubgroups, clean])
      subgroupInput.value = ''
    }
    emitAllFromState()
  }

  function removeTag(target: RuleTagTarget, val: string) {
    const norm = val.toLowerCase()
    if (target === 'include') {
      ruleState.value.includeKeywords = ruleState.value.includeKeywords.filter(k => k.toLowerCase() !== norm)
    } else if (target === 'exclude') {
      ruleState.value.excludeKeywords = ruleState.value.excludeKeywords.filter(k => k.toLowerCase() !== norm)
    } else {
      ruleState.value.allowedSubgroups = ruleState.value.allowedSubgroups.filter(k => k.toLowerCase() !== norm)
    }
    emitAllFromState()
  }

  function togglePreset(target: RuleTagTarget, tag: string) {
    const list = target === 'include'
      ? ruleState.value.includeKeywords
      : target === 'exclude'
        ? ruleState.value.excludeKeywords
        : ruleState.value.allowedSubgroups
    const exists = list.some(item => item.toLowerCase() === tag.toLowerCase())
    if (exists) removeTag(target, tag)
    else addTag(target, tag)
  }

  function isSelected(list: string[], tag: string) {
    return list.some(item => item.toLowerCase() === tag.toLowerCase())
  }

  function applyRawJsonEdit() {
    try {
      if (rawFilterJson.value.trim()) {
        const f = JSON.parse(rawFilterJson.value)
        if (!f || typeof f !== 'object' || Array.isArray(f)) throw new Error(t('ruleEditor.errFilterObj'))
      }
      if (rawExcludedJson.value.trim()) {
        const e = JSON.parse(rawExcludedJson.value)
        if (!Array.isArray(e)) throw new Error(t('ruleEditor.errExcludedArr'))
      }
      if (rawSubgroupsJson.value.trim()) {
        const s = JSON.parse(rawSubgroupsJson.value)
        if (!Array.isArray(s)) throw new Error(t('ruleEditor.errSubgroupsArr'))
      }
      jsonError.value = ''
      internalSync = true
      ruleState.value = parseRuleState(rawFilterJson.value, rawExcludedJson.value, rawSubgroupsJson.value)
      emit('update:filterJson', rawFilterJson.value)
      emit('update:excludedKeywords', rawExcludedJson.value || '[]')
      emit('update:allowedSubgroups', rawSubgroupsJson.value || '[]')
      void nextTick(() => { internalSync = false })
    } catch (e: any) {
      jsonError.value = e?.message || t('ruleEditor.errJsonInvalid')
    }
  }

  return {
    ruleState,
    rawFilterJson,
    rawExcludedJson,
    rawSubgroupsJson,
    jsonError,
    includeInput,
    excludeInput,
    subgroupInput,
    setResolution,
    addTag,
    removeTag,
    togglePreset,
    isSelected,
    applyRawJsonEdit,
  }
}
