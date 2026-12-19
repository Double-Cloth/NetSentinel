import { createContext, useContext, useLayoutEffect, useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { App, Button, ConfigProvider, theme, type ThemeConfig } from 'antd'
import { Icon } from '../shared/ui/Icon'
import zhCN from 'antd/locale/zh_CN'

const nonce = document.querySelector<HTMLMetaElement>('meta[name="style-nonce"]')?.content

export function useMedia(query: string) {
  const [matches, setMatches] = useState(() => window.matchMedia(query).matches)
  useEffect(() => {
    const media = window.matchMedia(query)
    const update = () => setMatches(media.matches)
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [query])
  return matches
}

const preferenceKey = 'netsentinel:theme'
const ThemeContext = createContext({ dark: false, toggle: () => {} })

function preference() {
  try {
    const value = localStorage.getItem(preferenceKey)
    return value === 'dark' || value === 'light' ? value : null
  } catch { return null }
}

export function ThemeToggle() {
  const { dark, toggle } = useContext(ThemeContext)
  const label = dark ? '切换到浅色模式' : '切换到深色模式'
  return <Button className="theme-toggle" type="text" aria-label={label} title={label}
    icon={<Icon name={dark ? 'sun' : 'moon'} />} onClick={toggle} />
}

export function DesignProvider({ children }: { children: ReactNode }) {
  const systemDark = useMedia('(prefers-color-scheme: dark)')
  const [mode, setMode] = useState(preference)
  const dark = mode ? mode === 'dark' : systemDark
  function toggle() {
    const next = dark ? 'light' : 'dark'
    setMode(next)
    try { localStorage.setItem(preferenceKey, next) } catch { /* 存储受限时仍可在当前页面切换。 */ }
  }
  useLayoutEffect(() => {
    document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
  }, [dark])
  useEffect(() => {
    function sync(event: StorageEvent) {
      if (!event.key || event.key === preferenceKey) setMode(preference())
    }
    window.addEventListener('storage', sync)
    return () => window.removeEventListener('storage', sync)
  }, [])
  const mobile = useMedia('(max-width: 760px)')
  const reduced = useMedia('(prefers-reduced-motion: reduce)')
  const primary = dark ? '#69b1ff' : '#1677ff'
  const config: ThemeConfig = {
    algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
    token: {
      colorPrimary: primary, colorInfo: primary, colorLink: dark ? primary : '#0969da',
      colorBgLayout: dark ? '#101114' : '#f5f5f5', colorBgContainer: dark ? '#1c1d21' : '#fff',
      colorText: dark ? '#f0f0f0' : '#202020', colorTextSecondary: dark ? '#bfbfbf' : '#666',
      colorBorderSecondary: dark ? '#35363a' : '#efefef',
      colorSuccessText: dark ? '#95de64' : '#287a17', colorErrorText: dark ? '#ff9c9c' : '#c52228',
      colorWarningText: dark ? '#ffd666' : '#965900',
      fontFamily: "Geist, 'Noto Sans SC Variable', 'Microsoft YaHei', sans-serif",
      fontFamilyCode: "ui-monospace, Consolas, 'Noto Sans SC Variable', monospace",
      fontSize: 14, fontSizeHeading1: 22, fontSizeHeading2: 16,
      fontWeightStrong: 600, borderRadius: 6, borderRadiusLG: 8,
      controlHeight: mobile ? 44 : 32, paddingLG: mobile ? 16 : 24, marginLG: mobile ? 12 : 24,
      boxShadowTertiary: dark ? '0 1px 3px #0003' : '0 1px 2px #00000008, 0 2px 6px #00000008',
      motion: !reduced, motionDurationMid: '0.2s', motionDurationSlow: '0.3s',
    },
    components: {
      Button: { fontWeight: 400, primaryColor: dark ? '#111' : '#fff' },
      Form: { itemMarginBottom: 20 },
      Table: {
        headerBg: dark ? '#26272b' : '#fafafa', rowHoverBg: dark ? '#232932' : '#f7faff',
        cellPaddingBlock: 14, cellPaddingInline: 16,
      },
    },
  }
  return <ConfigProvider locale={zhCN} select={{ suffix: <Icon name="down" /> }} button={{ autoInsertSpace: false }} theme={config} csp={nonce ? { nonce } : undefined}>
    <ThemeContext value={{ dark, toggle }}><Workspace>{children}</Workspace></ThemeContext>
  </ConfigProvider>
}

// 自有布局与数据可视化共用组件的语义令牌。
function Workspace({ children }: { children: ReactNode }) {
  const { token } = theme.useToken()
  const style = {
    '--background': token.colorBgLayout, '--surface': token.colorBgContainer,
    '--subtle': token.colorFillQuaternary, '--text': token.colorText, '--muted': token.colorTextSecondary,
    '--border': token.colorBorderSecondary, '--control': token.colorBorder, '--accent': token.colorLink,
    '--accent-soft': token.colorPrimaryBg, '--primary': token.colorPrimary,
    '--success': token.colorSuccessText, '--warning': token.colorWarningText, '--danger': token.colorErrorText,
    '--success-soft': token.colorSuccessBg, '--warning-soft': token.colorWarningBg, '--danger-soft': token.colorErrorBg,
    '--control-radius': token.borderRadius + 'px', '--radius': token.borderRadiusLG + 'px',
    '--gap': token.marginLG + 'px', '--inset': token.paddingLG + 'px', '--shadow': token.boxShadowTertiary,
    '--mono': token.fontFamilyCode, '--title': token.fontSizeHeading1 + 'px', '--section': token.fontSizeHeading2 + 'px',
    fontFamily: token.fontFamily, color: token.colorText, background: token.colorBgLayout, minHeight: '100dvh',
  } as CSSProperties
  return <App style={style}>{children}</App>
}
