import { describe, expect, it } from 'vitest'
import { normalizeCommit, shortCommit } from './version'

describe('version', () => {
  it('接受完整的 40 位提交哈希并转成小写', () => {
    expect(normalizeCommit('018B833ABC123DEF4567890ABCDEF1234567890')).toBe(
      '018b833abc123def4567890abcdef1234567890',
    )
  })

  it('拒绝空值与非提交哈希内容', () => {
    expect(normalizeCommit('')).toBe('')
    expect(normalizeCommit(undefined)).toBe('')
    expect(normalizeCommit('main')).toBe('')
    expect(normalizeCommit('feature-branch')).toBe('')
  })

  it('展示时取 7 位短哈希', () => {
    expect(shortCommit('018b833abc123def4567890abcdef1234567890')).toBe('018b833')
  })
})
