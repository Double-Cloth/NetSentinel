const paths = {
  message: 'M4 4h16a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H9l-6 4V5a1 1 0 0 1 1-1ZM7 9h10M7 13h6',
  expand: 'M14 4h6v6M20 4l-7 7M10 20H4v-6m0 6 7-7',
  shrink: 'M20 4l-6 6m0-6v6h6M4 20l6-6m0 6v-6H4',
  history: 'M3 5v5h5M3 10a9 9 0 1 1 1 7m8-10v5l3 2',
  trash: 'M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7',
  assistant: 'M12 3C6.5 3 2.5 6.5 2.5 11c0 2.2 1 4.3 3 5.8L4.5 21l5-2.3c.8.2 1.7.3 2.5.3 5.5 0 9.5-3.5 9.5-8s-4-8-9.5-8ZM8 10v2m4-5v8m4-6v4',
  sun: 'M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.4 1.4m11.2 11.2L19 19M5 19l1.4-1.4M17.6 6.4 19 5',
  moon: 'M21 14a9.5 9.5 0 0 1-11-11 9.5 9.5 0 1 0 11 11Z',
  send: 'M21 3 3 10l7 4 4 7 7-18ZM10 14 21 3',
  archive: 'M3 4h18v5H3ZM5 9v11h14V9m-9 4h4',
  info: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0ZM12 11v6m0-10v.4',
  lock: 'M5 10h14v11H5ZM8 10V7a4 4 0 0 1 8 0v3m-4 4v3',
  user: 'M17 7a5 5 0 1 1-10 0 5 5 0 1 1 10 0ZM3 22a9 8 0 0 1 18 0',
  filter: 'M3 6h18M6 12h12M10 18h4',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0Zm-2 5 6 6',
  upload: 'M12 16V3M6 9l6-6 6 6M4 15v5h16v-5',
  plus: 'M12 4v16M4 12h16',
  users: 'M14 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM2 21v-2a5 5 0 0 1 5-5h6a5 5 0 0 1 5 5v2m0-17q6 4 0 8m2 3q3 2 2 6',
  folder: 'M3 5h7l2 3h9v12H3Z',
  server: 'M3 4h18v6H3ZM3 14h18v6H3ZM7 7h1m-1 10h1',
  home: 'M2 11 12 2l10 9M4.5 9v12H10v-7h4v7h5.5V9',
  database: 'M3 6a9 3.6 0 1 0 18 0 9 3.6 0 1 0-18 0Zm0 0v12a9 3.6 0 0 0 18 0V6M3 12a9 3.6 0 0 0 18 0',
  layers: 'm12 2 10 5-10 5L2 7l10-5Zm-10 10 10 5 10-5M2 17l10 5 10-5',
  task: 'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Zm5 5 6 4-6 4V8Z',
  bell: 'M12 2v2M5 11a7 7 0 0 1 14 0c0 4 1.5 5 2.5 6.5H2.5C3.5 16 5 15 5 11Zm5 9a2.3 2.3 0 0 0 4 0',
  audit: 'M12 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11a2 2 0 0 1 2 2v8M7 7.5h7M7 12h5M7 16.5h3m4 1.5 2.5 2.5L22 15',
  settings: 'M10 2h4l.6 2.5 2.4 1.4 2.5-.7 2 3.5-1.9 1.8v3l1.9 1.8-2 3.5-2.5-.7-2.4 1.4L14 22h-4l-.6-2.5L7 18.1l-2.5.7-2-3.5 1.9-1.8v-3L2.5 8.7l2-3.5 2.5.7 2.4-1.4L10 2Zm5.5 10a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0',
  logout: 'M10 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h5m-1-9h13m-5-5 5 5-5 5',
  menu: 'M3 5h18M3 12h18M3 19h18',
  close: 'M5 5l14 14M5 19 19 5',
  clock: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0ZM12 6v6l4 2',
  calendar: 'M5 5h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2ZM7 3v4m10-4v4M3 10h18',
  refresh: 'M21 4v6h-6M3 20v-6h6m12-4a9.2 9.2 0 0 0-17.3-2M3 14a9.2 9.2 0 0 0 17.3 2',
  arrow: 'M3 12h18m-7-7 7 7-7 7',
  switch: 'M3 7h18l-5-5M21 17H3l5 5',
  right: 'm9 5 7 7-7 7',
  down: 'm5 9 7 7 7-7',
  check: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0Zm-15 0 3.5 3.5 6.5-7',
  error: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0ZM9 9l6 6m0-6-6 6',
}

export function Icon({ name, size = 18 }: { name: keyof typeof paths; size?: number }) {
  return <svg aria-hidden="true" className={name === 'down' ? 'chevron' : undefined} width={size} height={size} viewBox="0 0 24 24" fill="none"
    stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
    <path d={paths[name]} />
  </svg>
}

export function Brand() {
  return <span className="brand"><img src="/shield.svg" width="34" height="36" alt="" />NetSentinel</span>
}
