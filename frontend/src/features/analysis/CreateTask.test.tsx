import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { CreateTask } from './CreateTask'
import { TasksPanel } from './TasksPanel'

afterEach(() => vi.restoreAllMocks())
const session = { user: { id: 'analyst', username: 'analyst', role: 'analyst' }, permissions: ['tasks.create'], csrf_token: 'synthetic' } as Session

it('任务行按独立权限提供重跑、改名与删除，不从旧的管理标识推断权限', () => {
  const snapshot = { dataset_id: 'd1', dataset_digest: 'sample', parser_version: '1', engine_build: '1' }
  const items = [
    { id: 't1', source_host: 'fixture', created_at_us: 0, status: 'succeeded', origin: 'manual', snapshot },
    { id: 't2', source_host: 'corrupt', created_at_us: 0, status: 'succeeded', origin: 'manual', error_code: 'INPUT_SNAPSHOT_INVALID' },
  ]
  vi.spyOn(business, 'useAPI').mockReturnValue({
    data: { items, limit: 25, offset: 0, has_more: false }, loading: false, error: undefined, reload: vi.fn(),
  })
  const render = (permissions: string[]) => renderToStaticMarkup(
    <TasksPanel session={{ ...session, permissions }} search="" go={vi.fn()} onNavigate={vi.fn()} />)
  expect(render(['tasks.create', 'tasks.manage'])).not.toMatch(/aria-label="重跑 |编辑名称|管理任务/)
  const analyst = render(['tasks.create', 'tasks.rerun'])
  expect(analyst).toContain('aria-label="重跑 fixture')
  expect(analyst).not.toContain('aria-label="重跑 corrupt')
  expect(analyst).not.toMatch(/编辑名称|管理任务/)
  const admin = render(['tasks.edit', 'tasks.delete'])
  expect(admin).toContain('编辑名称 t1')
  expect(admin).toContain('管理任务')
})

it('默认模式继续使用当前启用规则，并提供显式版本入口', () => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/datasets/input-a' ? { id: 'input-a', source_host: 'fixture', created_at_us: 0, format: 'ssh_rfc3339', status: 'ready', valid_lines: 5 }
      : { items: [], limit: 100, offset: 0, has_more: false },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<CreateTask session={session} datasetID="input-a" go={vi.fn()} />)
  expect(html).toContain('指定规则版本')
  expect(html).toContain('当前启用规则')
  expect(html).toContain('fixture')
  expect(html).toContain('5 条有效事件')
  expect(vi.mocked(business.useAPI).mock.calls.map(([path]) => path)).not.toContain('/rules')
})

it('数据集请求失败时保留输入，显示重试且禁止创建', () => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/datasets/input-a' ? undefined : { items: [], limit: 100, offset: 0, has_more: false },
    loading: false, error: path === '/datasets/input-a' ? '无法连接服务，请重试。' : undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<CreateTask session={session} datasetID="input-a" go={vi.fn()} />)
  expect(html).toContain('input-a')
  expect(html).toContain('无法连接服务')
  expect(html).toContain('重新加载')
  expect(html).toMatch(/<button[^>]*disabled=""[^>]*>[^]*?创建复核任务/)
})

it('审计者没有创建表单和规则选择的写入口', () => {
  vi.spyOn(business, 'useAPI').mockReturnValue({
    data: { items: [], limit: 25, offset: 0, has_more: false }, loading: false, error: undefined, reload: vi.fn(),
  })
  const html = renderToStaticMarkup(<TasksPanel session={{ ...session, permissions: [] }} search="" go={vi.fn()} onNavigate={vi.fn()} />)
  expect(html).toContain('审计者仅可查看')
  expect(html).not.toContain('创建复核任务')
  expect(html).not.toContain('指定规则版本')
})
