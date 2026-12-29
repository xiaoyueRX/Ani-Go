<script setup lang="ts">
import NotificationChannelCard from './NotificationChannelCard.vue'
import type { NotificationChannelItem, NotificationTestResult } from '../../composables/useNotificationCenter'

defineProps<{
  channel: NotificationChannelItem
  toggling: boolean
  testingId: number | null
  feedback?: NotificationTestResult
  channelTypeLabel: (type: string) => string
  eventLabel: (ev: string) => string
}>()

const emit = defineEmits<{
  (e: 'toggle', channel: NotificationChannelItem): void
  (e: 'test', channel: NotificationChannelItem): void
  (e: 'edit', channel: NotificationChannelItem): void
  (e: 'remove', channel: NotificationChannelItem): void
}>()
</script>

<template>
  <NotificationChannelCard
    :channel="channel"
    :toggling="toggling"
    :testing-id="testingId"
    :feedback="feedback"
    :channel-type-label="channelTypeLabel"
    :event-label="eventLabel"
    @toggle="ch => emit('toggle', ch)"
    @test="ch => emit('test', ch)"
    @edit="ch => emit('edit', ch)"
    @remove="ch => emit('remove', ch)"
  />
</template>
