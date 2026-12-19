import { useEffect, useState } from 'react'

// 服务端给出采样时的年龄，本地只累计经过的时间，不依赖两端时钟同步。
export function watchSuccessAge(ageUS: number, update: (seconds: number) => void) {
  const start = performance.now()
  let timer: number | undefined
  function tick() {
    window.clearTimeout(timer)
    if (document.hidden) return
    const ageMS = ageUS / 1000 + (performance.now() - start)
    update(Math.floor(ageMS / 1000))
    timer = window.setTimeout(tick, Math.ceil(1000 - ageMS % 1000))
  }
  tick()
  document.addEventListener('visibilitychange', tick)
  return () => {
    window.clearTimeout(timer)
    document.removeEventListener('visibilitychange', tick)
  }
}

export function SuccessAge({ ageUS }: { ageUS: number }) {
  const [seconds, setSeconds] = useState(() => Math.floor(ageUS / 1e6))
  useEffect(() => watchSuccessAge(ageUS, setSeconds), [ageUS])
  return <small>{seconds} 秒前成功</small>
}
