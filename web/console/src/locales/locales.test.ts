import { describe, expect, it } from 'vitest'
import en from './en.json'
import ptBR from './pt-BR.json'

function collectKeys(obj: Record<string, unknown>, prefix = ''): string[] {
  const keys: string[] = []
  for (const [key, value] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${key}` : key
    if (typeof value === 'object' && value !== null && !Array.isArray(value)) {
      keys.push(...collectKeys(value as Record<string, unknown>, full))
    } else {
      keys.push(full)
    }
  }
  return keys.sort()
}

describe('locale translations', () => {
  it('keeps pt-BR and en translation keys identical', () => {
    expect(collectKeys(ptBR)).toEqual(collectKeys(en))
  })
})
