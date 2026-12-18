export interface Dataset {
  display_name?: string
  row_version?: number
  deleted?: boolean
  batch?: { source_id: string; generation: string; start_offset: number; end_offset: number; first_line: number }
  id: string
  digest: string
  format: string
  source_host: string
  parser_version: string
  year?: number
  timezone?: string
  status: 'ready' | 'failed'
  total_lines: number
  valid_lines: number
  ignored_lines: number
  error_lines: number
  created_at_us: number
}

export interface LogEvent {
  dataset_id: string
  event_id: string
  event_index: number
  event_time_us: number
  source: string
  source_host: string
  kind: string
  src_ip: string
  user?: { name: string }
  http?: { method: string; path: string; status: number }
  raw_ref: { file_id: string; line_no: number; raw_hash: string }
}

export interface RawLine {
  line_no: number
  byte_offset: number
  byte_length: number
  raw_hash: string
  classification: 'event' | 'ignored' | 'error'
  code?: string
  text: string
}

export const formats: Record<string, string> = { ssh_rfc3339: 'SSH RFC3339', ssh_rfc3164: 'SSH RFC3164', nginx_combined: 'Nginx combined', nginx_json_v1: 'Nginx JSON v1' }
export const classifications = { event: '有效事件', ignored: '忽略行', error: '异常行' }
