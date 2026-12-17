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

function select(key) {
  selected = key
  byId('preview').textContent = '每轮 ' + scenes[key][1]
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

function render(data) {
  byId('plan').textContent = data.scene
    ? scenes[data.scene][0] + ' · 每 ' + data.interval + ' 秒一次' +
      (data.background ? '，另有日常登录' : '') + '。下轮约 ' + data.remaining + ' 秒后。'
    : '自动写入已停止'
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
  let message = ''
  try {
    if (action) {
      const response = await fetch('/control', {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({action, scene: selected, interval: byId('interval').valueAsNumber, version: state.version}),
        signal: AbortSignal.timeout(8000),
      })
      message = response.ok ? {once:'已写入一轮日志', start:'已写入首轮并开始持续生成', stop:'已停止自动写入'}[action]
        : response.status === 409 ? '计划已变化，请核对后重新操作。' : '操作失败，请核对当前计划。'
      byId('feedback').textContent = ''
    }
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
    const response = await fetch('/state', {signal})
    if (!response.ok) {
      if ([401, 403].includes(response.status)) {
        byId('records').replaceChildren()
        byId('plan').textContent = '无访问权限'
      }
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
    byId('feedback').textContent = ''
    byId('error').textContent = '无法确认当前状态，请重试连接并核对记录。' + (lastRead ? '上次读取 UTC ' + lastRead : '')
    byId('retry').hidden = false
  } finally {
    if (!controller.signal.aborted) {
      writing = false
      controls()
    }
  }
}

byId('retry').onclick = () => sync()
byId('once').onclick = () => sync('once')
byId('stop').onclick = () => sync('stop')
byId('start').onclick = () => {
  if (byId('interval').reportValidity()) sync('start')
}
sync()
