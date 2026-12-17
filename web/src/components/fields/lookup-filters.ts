import { createContext, useContext } from 'react'

export type LookupFilters = Record<string, Record<string, string>>

export const LookupFiltersContext = createContext<LookupFilters>({})

export function useLookupFilter(recordType: string): Record<string, string> | undefined {
  return useContext(LookupFiltersContext)[recordType]
}
