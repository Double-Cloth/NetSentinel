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
let authorization
const password = byId('password')

function reveal(visible) {
  password.type = visible ? 'text' : 'password'
  byId('reveal').textContent = visible ? '隐藏' : '显示'
  byId('reveal').setAttribute('aria-label', byId('reveal').textContent + '密码')
}

function showLogin(message) {
  authorization = null
  byId('console').hidden = true
  byId('login').hidden = false
  byId('login-error').textContent = message
  reveal(false)
  password.value = ''
  password.focus()
}

byId('reveal').onclick = () => reveal(password.type === 'password')
byId('logout').onclick = () => location.reload()
byId('copy').onclick = async () => {
  try {
    await navigator.clipboard.writeText(byId('command').textContent)
    byId('copied').textContent = '命令已复制'
  } catch {
    byId('copied').textContent = '请手动复制上方命令'
  }
}

byId('signin').onsubmit = async event => {
  event.preventDefault()
  const submit = byId('submit')
  if (submit.disabled) return
  const value = password.value.trim()
  if (!/^[A-Za-z0-9_-]+$/.test(value)) return showLogin('请只粘贴模拟台密码。')
  byId('login-error').textContent = ''
  password.readOnly = submit.disabled = true
  submit.textContent = '正在登录…'
  // 仅在当前页面内存中保留请求头，不依赖浏览器缓存的旧凭据。
  authorization = 'Basic ' + btoa('lab:' + value)
  password.value = ''
  reveal(false)
  try {
    await sync()
  } finally {
    password.readOnly = submit.disabled = false
    submit.textContent = '登录模拟台'
  }
}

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
  if (seconds && !document.hidden) tick = setTimeout(countdown, remaining - (seconds - 1) * 1000)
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
    const focused = list.contains(document.activeElement) && document.activeElement.closest('details')?.dataset.time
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
      if (focused === timestamp) summary.focus({ preventScroll: true })
    }
  }
}

async function sync(action) {
  if (writing || !authorization) return
  const signingIn = !byId('login').hidden
  clearTimeout(timer)
  pendingRead?.abort()
  const controller = new AbortController()
  pendingRead = controller
  writing = Boolean(action)
  controls()
  if (action) byId('feedback').textContent = {once:'正在写入…', start:'正在启动…', stop:'正在停止…'}[action]
  byId('retry').disabled = true
  let message = ''
  let denied = 0
  try {
    if (action) {
      const response = await fetch('/control', {
        method: 'POST', credentials: 'omit', headers: {'Content-Type': 'application/json', Authorization: authorization},
        body: JSON.stringify({action, scene: selected, interval: byId('interval').valueAsNumber, version: state.version}),
        signal: AbortSignal.timeout(8000),
      })
      message = response.ok ? {once:'已写入一轮日志', start:'已写入首轮并开始持续生成', stop:'已停止自动写入'}[action]
        : response.status === 409 ? '计划已变化，请核对后重新操作。' : '操作失败，请核对当前计划。'
      if ([401, 403].includes(response.status)) {
        denied = response.status
        throw new Error()
      }
    }
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
    const response = await fetch('/state', {signal, credentials: 'omit', headers: {Authorization: authorization}})
    if (!response.ok) {
      if ([401, 403].includes(response.status)) denied = response.status
      throw new Error()
    }
    const data = await response.json()
    if (controller.signal.aborted) return
    state = data
    render(state)
    if (signingIn) {
      byId('login').hidden = true
      byId('console').hidden = false
      byId('heading').focus()
    }
    lastRead = new Date().toISOString()
    byId('error').textContent = state.error
    byId('retry').hidden = true
    if (message) byId('feedback').textContent = message
    if (!document.hidden) timer = setTimeout(() => sync(), 2000)
  } catch {
    if (controller.signal.aborted) return
    state = null
    renderPlan(null, denied ? '无访问权限' : '连接中断')
    byId('feedback').textContent = ''
    if (denied || signingIn) {
      byId('records').replaceChildren()
      byId('error').textContent = ''
      lastRead = null
      if (denied === 403) return showLogin('访问受限，请使用启动窗口中的本机地址。')
      if (denied === 401) return showLogin(signingIn ? '密码错误，请核对模拟台密码后重试。' : '密码已失效，请重新登录。')
      return showLogin('无法连接模拟台，请检查 stream 服务后重试。')
    }
    byId('error').textContent = (message || (action ? '操作结果未知。' : '')) + '无法确认当前状态，请重试连接并核对记录。' + (lastRead ? '上次读取 UTC ' + lastRead : '')
    byId('retry').hidden = false
  } finally {
    if (!controller.signal.aborted) {
      writing = false
      byId('retry').disabled = false
      controls()
    }
  }
}

document.addEventListener('visibilitychange', () => {
  clearTimeout(timer)
  clearTimeout(tick)
  if (!document.hidden && state && !writing) sync()
})

byId('retry').onclick = () => sync()
byId('once').onclick = () => sync('once')
byId('stop').onclick = () => sync('stop')
byId('schedule').onsubmit = event => {
  event.preventDefault()
  if (state) sync('start')
}
