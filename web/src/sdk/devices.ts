import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/api/schema'

export type Device = components['schemas']['ApiTokenResponse']
export type DevicePairing = components['schemas']['DevicePairingResponse']
export type CreateDeviceBody = components['schemas']['CreateApiTokenRequest']
export type PairedDevice = components['schemas']['PairedDeviceResponse']

export const devicesKeys = {
  all: ['devices'] as const,
}

export const devicesApi = {
  list: () => api.get<Device[]>('/v1/devices'),
  create: (body: CreateDeviceBody) => api.post<DevicePairing>('/v1/devices', body),
  pairingCode: (id: string) => api.post<DevicePairing>(`/v1/devices/${encodeURIComponent(id)}/pairing`),
  revoke: (id: string) => api.post<Device>(`/v1/devices/${encodeURIComponent(id)}/revoke`),
  pair: (code: string) => api.post<PairedDevice>('/v1/public/devices/pair', { code }),
  forget: () => api.post<void>('/v1/public/devices/forget'),
}

export function useDevices(enabled = true) {
  return useQuery({ queryKey: devicesKeys.all, queryFn: devicesApi.list, enabled })
}

export function useInvalidateDevices() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: devicesKeys.all })
}

export function deviceActive(device: Device, now: Date = new Date()): boolean {
  return !device.revoked_at && (!device.expires_at || new Date(device.expires_at) > now)
}
