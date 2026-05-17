import { controlApi } from './client'
import type { V1NotifyChannel, V1NotifyDelivery, V1NotifySettings } from './generated/control'
import { fromWire, toWire, WIRE_NOTIFY_EVENT, WIRE_NOTIFY_KIND, WIRE_NOTIFY_TRIGGER } from './wire'

type Full<T> = import('./types').Full<T>

export type NotifyKind = 'dingtalk' | 'wecom'
export type NotifyOn = 'always' | 'failure'
export type NotifyChannel = Full<Omit<V1NotifyChannel, 'kind' | 'on'> & { kind?: NotifyKind; on?: NotifyOn }>
export type NotifySettings = Full<Omit<V1NotifySettings, 'channels'> & { channels: NotifyChannel[] | null }>
export type NotifyDelivery = Full<
  Omit<V1NotifyDelivery, 'kind' | 'event'> & { kind?: string; event?: string }
>

function channelFromWire(channel: V1NotifyChannel): NotifyChannel {
  return {
    id: channel.id ?? '',
    name: channel.name ?? '',
    url: channel.url ?? '',
    enabled: channel.enabled ?? false,
    kind: fromWire(WIRE_NOTIFY_KIND, channel.kind) as NotifyKind,
    on: fromWire(WIRE_NOTIFY_TRIGGER, channel.on) as NotifyOn,
  }
}

function channelToWire(channel: Partial<NotifyChannel>): V1NotifyChannel {
  return {
    ...channel,
    kind: toWire(WIRE_NOTIFY_KIND, channel.kind) as V1NotifyChannel['kind'],
    on: toWire(WIRE_NOTIFY_TRIGGER, channel.on) as V1NotifyChannel['on'],
  } as V1NotifyChannel
}

function settingsFromWire(settings?: V1NotifySettings): NotifySettings {
  return {
    ...settings,
    enabled: settings?.enabled ?? false,
    channels: settings?.channels?.map(channelFromWire) ?? null,
  } as NotifySettings
}

function deliveryFromWire(delivery: V1NotifyDelivery): NotifyDelivery {
  return {
    ...delivery,
    kind: fromWire(WIRE_NOTIFY_KIND, delivery.kind) ?? delivery.kind,
    event: fromWire(WIRE_NOTIFY_EVENT, delivery.event) ?? delivery.event,
  } as NotifyDelivery
}

export const notifyApi = {
  notifySettings: () =>
    controlApi.getNotify().then(res => ({
      ...res,
      settings: settingsFromWire(res.settings),
      preview: { title: res.preview?.title ?? '', markdown: res.preview?.markdown ?? '' },
      deliveries: res.deliveries?.map(deliveryFromWire) ?? null,
    })),
  saveNotify: (input: { enabled: boolean; channels: NotifyChannel[] }) =>
    controlApi
      .saveNotify({ body: { enabled: input.enabled, channels: input.channels.map(channelToWire) } })
      .then(res => ({ ...res, settings: settingsFromWire(res.settings) })),
  testNotify: (input: { id?: string; channel?: Partial<NotifyChannel> }) =>
    controlApi
      .testNotify({
        body: { id: input.id, channel: input.channel && channelToWire(input.channel) },
      })
      .then(res => ({ ...res, delivery: deliveryFromWire(res.delivery!) })),
}
