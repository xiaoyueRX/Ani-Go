import { ref } from 'vue'

export function parseInitialWashOverride(raw: unknown): Record<string, any> {
  if (typeof raw !== 'string' || !raw.trim()) return {}
  try {
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

export function useWashOverrideForm(rawPolicy: unknown) {
  const initialWashRaw = typeof rawPolicy === 'string' ? rawPolicy.trim() : ''
  const initialWashObj = parseInitialWashOverride(initialWashRaw)

  const washEnabledMode = ref<'inherit' | 'enabled' | 'disabled'>(
    initialWashObj.enabled === true ? 'enabled' : initialWashObj.enabled === false ? 'disabled' : 'inherit'
  )
  const washDryRunMode = ref<'inherit' | 'on' | 'off'>(
    initialWashObj.dry_run === true ? 'on' : initialWashObj.dry_run === false ? 'off' : 'inherit'
  )
  const washMinScoreDelta = ref<string>(
    typeof initialWashObj.min_score_delta === 'number' ? String(initialWashObj.min_score_delta) : ''
  )
  const washCleanupPolicy = ref<'inherit' | 'delayed' | 'immediate'>(
    initialWashObj.cleanup_policy === 'delayed' || initialWashObj.cleanup_policy === 'immediate'
      ? initialWashObj.cleanup_policy
      : 'inherit'
  )
  const washCleanupDelayHours = ref<string>(
    typeof initialWashObj.cleanup_delay_hours === 'number' ? String(initialWashObj.cleanup_delay_hours) : ''
  )
  const washSubgroupOrder = ref<string>(
    Array.isArray(initialWashObj.subgroup_weights)
      ? initialWashObj.subgroup_weights.map((item: any) => String(item?.name || '').trim()).filter(Boolean).join(', ')
      : ''
  )

  function buildWashPolicyJSON(): string {
    const ov: Record<string, any> = { ...initialWashObj }
    delete ov.enabled
    delete ov.dry_run
    delete ov.min_score_delta
    delete ov.cleanup_policy
    delete ov.cleanup_delay_hours
    delete ov.subgroup_weights

    if (washEnabledMode.value === 'enabled') ov.enabled = true
    else if (washEnabledMode.value === 'disabled') ov.enabled = false

    if (washDryRunMode.value === 'on') ov.dry_run = true
    else if (washDryRunMode.value === 'off') ov.dry_run = false

    const deltaStr = String(washMinScoreDelta.value ?? '').trim()
    if (deltaStr !== '' && !Number.isNaN(Number(deltaStr))) {
      ov.min_score_delta = Math.max(0, Math.round(Number(deltaStr)))
    }

    if (washCleanupPolicy.value !== 'inherit') {
      ov.cleanup_policy = washCleanupPolicy.value
    }

    const delayStr = String(washCleanupDelayHours.value ?? '').trim()
    if (delayStr !== '' && !Number.isNaN(Number(delayStr))) {
      ov.cleanup_delay_hours = Math.max(1, Math.round(Number(delayStr)))
    }

    const groups = washSubgroupOrder.value
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)
    if (groups.length > 0) {
      ov.subgroup_weights = groups.map((name, idx) => ({
        name,
        score: Math.max(50, 300 - idx * 40),
      }))
    }

    if (Object.keys(ov).length === 0) return ''
    return JSON.stringify(ov)
  }

  const initialWashSerialized = buildWashPolicyJSON()

  return {
    washEnabledMode,
    washDryRunMode,
    washMinScoreDelta,
    washCleanupPolicy,
    washCleanupDelayHours,
    washSubgroupOrder,
    buildWashPolicyJSON,
    initialWashSerialized,
  }
}
