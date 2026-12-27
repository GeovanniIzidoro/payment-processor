export interface Payment {
  payment_id: string
  account_id: string
  amount_cents: number
  currency: string
  status: string
  risk_score: number
  reasons: string[]
  merchant_category: string
  created_at_unix_ms: number
  trace_id?: string
}

export interface PaymentRequest {
  account_id: string
  card_fingerprint: string
  amount_cents: number
  currency: string
  merchant_category: string
}

export interface LedgerAccount {
  account_id: string
  owner_name: string
  currency: string
  created_at_unix_ms: number
}

export interface CursorPage<T> {
  items: T[]
  next_cursor: string
}

export interface AccountHistoryEntry {
  payment_id: string
  amount_cents: number
  currency: string
  status: string
  merchant_category: string
  client_ip: string
  occurred_at_unix_ms: number
}

export interface CreateAccountRequest {
  owner_name: string
  currency: string
}

export interface PaymentResult {
  payment_id: string
  status: string
  risk_score: number
  reasons: string[]
  replayed: boolean
  trace_id?: string
}

export interface Review {
  payment_id: string
  reasons?: string[]
  account_name?: string
  status: string
  report: string
  report_pt_br: string
  recommendation: string
  decision: string
  decided_by: string
  decision_reason?: string
  decision_history?: ReviewDecisionHistory[]
  amount_cents: number
  currency: string
  merchant_category: string
  risk_score: number
  created_at_unix_ms: number
  updated_at_unix_ms: number
  account_id?: string
}

export interface ReviewDecisionHistory {
  decision: string
  operator: string
  reason: string
  created_at_unix_ms: number
}

export interface ReviewProgress {
  payment_id: string
  step: string
  detail: string
  at: string
}

export type ReviewDecision = 'approved' | 'denied'
