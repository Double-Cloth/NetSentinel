import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { App, ConfigProvider, theme, type ThemeConfig } from 'antd'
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

export function DesignProvider({ children }: { children: ReactNode }) {
  const dark = useMedia('(prefers-color-scheme: dark)')
  const mobile = useMedia('(max-width: 760px)')
  const reduced = useMedia('(prefers-reduced-motion: reduce)')
  const primary = dark ? '#91adff' : '#304fd4'
  const config: ThemeConfig = {
    algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
    token: {
      colorPrimary: dark ? '#a2baff' : primary, colorLink: primary, colorInfo: primary,
      colorBgLayout: dark ? '#0d1321' : '#f3f5fb', colorBgContainer: dark ? '#171f31' : '#ffffff',
      colorText: dark ? '#e8edff' : '#101a35', colorTextSecondary: dark ? '#b6c2dc' : '#56647e',
      colorSuccessBg: dark ? '#11362f' : '#e4f8ef', colorSuccessText: dark ? '#75dbab' : '#08764d', colorErrorText: dark ? '#ff9b9e' : '#b52340',
      colorWarningText: dark ? '#f5c876' : '#905807',
      colorBorderSecondary: dark ? '#2e3951' : '#dfe5f1',
      fontFamily: "Geist, 'Noto Sans SC Variable', 'Microsoft YaHei', sans-serif",
      fontFamilyCode: "ui-monospace, Consolas, 'Noto Sans SC Variable', monospace",
      fontSize: 14, fontSizeHeading1: mobile ? 24 : 30, fontSizeHeading2: 19,
      fontWeightStrong: 600, borderRadius: 8, borderRadiusLG: 14,
      controlHeight: mobile ? 44 : 38, paddingLG: mobile ? 16 : 24, marginLG: mobile ? 14 : 20,
      boxShadowTertiary: dark ? 'none' : '0 3px 12px rgb(24 45 108 / 4%)',
      motion: !reduced, motionDurationMid: '0.16s',
    },
    components: {
      Button: {
        fontWeight: 600, primaryShadow: 'none', defaultShadow: 'none',
        defaultGhostColor: '#fff', defaultGhostBorderColor: '#7082a6',
        primaryColor: dark ? '#091532' : '#fff',
      },
      Menu: {
        darkItemBg: '#091532', darkItemColor: '#ced9f5', darkItemSelectedBg: '#21356a',
        darkItemSelectedColor: '#ffffff', horizontalLineHeight: '66px', itemHeight: 48,
      },
      Form: { itemMarginBottom: 20 },
      Table: { headerBg: dark ? '#202c43' : '#edf1fa', rowHoverBg: dark ? '#1e2b47' : '#f5f8ff', cellPaddingBlock: 12, cellPaddingInline: 14, headerSplitColor: 'transparent' },
    },
  }
  return <ConfigProvider locale={zhCN} select={{ suffix: <Icon name="down" /> }} button={{ autoInsertSpace: false }} theme={config} csp={nonce ? { nonce } : undefined}>
    <Workspace>{children}</Workspace>
  </ConfigProvider>
}

// 自有布局与数据可视化共用组件的语义令牌。
function Workspace({ children }: { children: ReactNode }) {
  const { token } = theme.useToken()
  const style = {
    '--background': token.colorBgLayout, '--surface': token.colorBgContainer,
    '--subtle': token.colorFillQuaternary, '--text': token.colorText, '--muted': token.colorTextSecondary,
    '--border': token.colorBorderSecondary, '--control': token.colorBorder, '--accent': token.colorLink,
    '--accent-soft': token.colorPrimaryBg,
    '--success': token.colorSuccessText, '--warning': token.colorWarningText, '--danger': token.colorErrorText,
    '--success-soft': token.colorSuccessBg, '--warning-soft': token.colorWarningBg, '--danger-soft': token.colorErrorBg,
    '--control-radius': token.borderRadius + 'px', '--radius': token.borderRadiusLG + 'px',
    '--gap': token.marginLG + 'px', '--inset': token.paddingLG + 'px', '--shadow': token.boxShadowTertiary,
    '--mono': token.fontFamilyCode, '--title': token.fontSizeHeading1 + 'px', '--section': token.fontSizeHeading2 + 'px',
    fontFamily: token.fontFamily, color: token.colorText, background: token.colorBgLayout, minHeight: '100dvh',
  } as CSSProperties
  return <App style={style}>{children}</App>
}
