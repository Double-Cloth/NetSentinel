const scenes = {
  test: ['全部 SSH 规则', '16 行 · R-001、R-003、R-004、R-005'],
  'R-001': ['同一账号连续失败', '5 行 · R-001 中危'],
  'R-003': ['连续失败后登录成功', '6 行 · R-003 高危，同时命中 R-001'],
  'R-004': ['同一地址尝试多个账号', '5 行 · R-004 高危'],
  'R-005': ['密集尝试无效用户', '10 行 · R-005 中危，同时命中 R-004'],
  normal: ['正常登录', '1 行 · 对照样本，预期无告警'],
}
const byId = id => document.getElementById(id)
let selected = 'test'
let state, timer, lastRead
let pendingRead
let writing = false
let deadline, tick

function select(key) {
  selected = key
  byId('preview').textContent = scenes[key][0] + ' · 每轮 ' + scenes[key][1].split(' · ')[0]
  byId('feedback').textContent = ''
}

for (const [key, [title, hint]] of Object.entries(scenes)) {
  const label = document.createElement('label')
  label.innerHTML = '<input type="radio" name="scene"><span><strong></strong><small></small></span>'
  const radio = label.querySelector('input')
  radio.checked = key === selected
  radio.onchange = () => select(key)
  label.querySelector('strong').textContent = title
  label.querySelector('small').textContent = hint
  byId('scenes').append(label)
}
select(selected)

function controls() {
  byId('once').disabled = byId('start').disabled = writing || !state
  byId('stop').disabled = writing || !state?.scene
}

function countdown() {
  const remaining = Math.max(0, deadline - performance.now())
  const seconds = Math.ceil(remaining / 1000)
  const digits = value => String(value).padStart(2, '0')
  byId('countdown').classList.toggle('waiting', !seconds)
  byId('countdown').textContent = seconds
    ? digits(Math.floor(seconds / 60)) + ':' + digits(seconds % 60)
    : '等待同步'
  if (seconds) tick = setTimeout(countdown, remaining - (seconds - 1) * 1000)
}

function renderPlan(data, status) {
  clearTimeout(tick)
  const active = Boolean(data?.scene)
  byId('next').hidden = !active
  byId('status').classList.toggle('active', active)
  if (byId('status').textContent !== status) byId('status').textContent = status
  if (!active) {
    deadline = null
    byId('countdown').textContent = ''
    byId('plan').textContent = ''
    return
  }
  // 服务端按整秒取近似值，保留秒内相位，避免每次轮询都推迟下一跳。
  const target = performance.now() + data.remaining * 1000
  if (deadline == null || Math.abs(target - deadline) >= 1000) deadline = target
  countdown()
  byId('plan').textContent = scenes[data.scene][0] + ' · 每 ' + data.interval + ' 秒' +
    (data.background ? ' · 含日常登录' : '')
}

function render(data) {
  renderPlan(data, data.scene ? '运行中' : '自动写入已停止')
  const list = byId('records')
  if (list.dataset.latest !== data.records[0]?.timestamp || !list.children.length) {
    const opened = new Set([...list.querySelectorAll('details[open]')].map(el => el.dataset.time))
    list.replaceChildren()
    list.dataset.latest = data.records[0]?.timestamp || ''
    if (!data.records.length) list.textContent = '暂无写入记录'
    for (const {timestamp, scene, lines} of data.records) {
      const row = document.createElement('details')
      row.dataset.time = timestamp
      row.open = opened.has(timestamp)
      const summary = document.createElement('summary')
      summary.textContent = timestamp.replace('T', ' ') + ' · ' + scenes[scene][0] + ' · ' + lines.length + ' 行'
      const pre = document.createElement('pre')
      pre.textContent = lines.join('\n')
      row.append(summary, pre)
      list.append(row)
    }
  }
}

async function sync(action) {
  if (writing) return
  clearTimeout(timer)
  pendingRead?.abort()
  const controller = new AbortController()
  pendingRead = controller
  writing = Boolean(action)
  controls()
  if (action) byId('feedback').textContent = {once:'正在写入…', start:'正在启动…', stop:'正在停止…'}[action]
  byId('retry').disabled = true
  let message = ''
  let denied = false
  try {
    if (action) {
      const response = await fetch('/control', {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({action, scene: selected, interval: byId('interval').valueAsNumber, version: state.version}),
        signal: AbortSignal.timeout(8000),
      })
      message = response.ok ? {once:'已写入一轮日志', start:'已写入首轮并开始持续生成', stop:'已停止自动写入'}[action]
        : response.status === 409 ? '计划已变化，请核对后重新操作。' : '操作失败，请核对当前计划。'
      denied = [401, 403].includes(response.status)
      if (denied) throw new Error()
    }
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
    const response = await fetch('/state', {signal})
    if (!response.ok) {
      denied = [401, 403].includes(response.status)
      throw new Error()
    }
    const data = await response.json()
    if (controller.signal.aborted) return
    state = data
    render(state)
    lastRead = new Date().toISOString()
    byId('error').textContent = state.error
    byId('retry').hidden = true
    if (message) byId('feedback').textContent = message
    timer = setTimeout(() => sync(), 2000)
  } catch {
    if (controller.signal.aborted) return
    state = null
    renderPlan(null, denied ? '无访问权限' : '连接中断')
    if (denied) byId('records').replaceChildren()
    byId('feedback').textContent = ''
    byId('error').textContent = denied ? '请核对本次启动的登录凭据。'
      : '无法确认当前状态，请重试连接并核对记录。' + (lastRead ? '上次读取 UTC ' + lastRead : '')
    byId('retry').hidden = false
  } finally {
    if (!controller.signal.aborted) {
      writing = false
      byId('retry').disabled = false
      controls()
    }
  }
}

byId('retry').onclick = () => sync()
byId('once').onclick = () => sync('once')
byId('stop').onclick = () => sync('stop')
byId('schedule').onsubmit = event => {
  event.preventDefault()
  if (state) sync('start')
}
sync()
