export type WorkspaceRole = 'owner' | 'admin' | 'operator' | 'viewer'

export type WorkspaceMember = {
  id: string
  first_name: string
  last_name: string
  email: string
  role: WorkspaceRole
  created_at: string
}
export type WorkspaceInvitation = { id: string; email: string; role: WorkspaceRole; status: string; created_at: string; expires_at: string }

export async function listWorkspaceInvitations(): Promise<WorkspaceInvitation[]> {
  const response = await fetch('/v1/auth/workspace/invitations', { credentials: 'same-origin' })
  if (!response.ok) throw new Error(await errorCode(response))
  const body: unknown = await response.json()
  if (!isRecord(body) || !Array.isArray(body.invitations)) throw new Error('invalid_response')
  return body.invitations as WorkspaceInvitation[]
}
export async function cancelWorkspaceInvitation(id: string): Promise<void> {
  const response = await fetch(`/v1/auth/workspace/invitations/${encodeURIComponent(id)}`, { method: 'DELETE', credentials: 'same-origin' })
  if (!response.ok) throw new Error(await errorCode(response))
}
export async function resendWorkspaceInvitation(id: string): Promise<void> {
  const response = await fetch(`/v1/auth/workspace/invitations/${encodeURIComponent(id)}/resend`, { method: 'POST', credentials: 'same-origin' })
  if (!response.ok) throw new Error(await errorCode(response))
}

export async function listWorkspaceMembers(): Promise<WorkspaceMember[]> {
  const response = await fetch('/v1/auth/workspace/members', { credentials: 'same-origin' })
  if (!response.ok) throw new Error(await errorCode(response))
  const body: unknown = await response.json()
  if (!isRecord(body) || !Array.isArray(body.members)) throw new Error('invalid_response')
  return body.members as WorkspaceMember[]
}

export async function addWorkspaceMember(email: string, role: Exclude<WorkspaceRole, 'owner'>): Promise<'added' | 'invited'> {
  const response = await fetch('/v1/auth/workspace/members', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, role }),
  })
  if (!response.ok) throw new Error(await errorCode(response))
  return response.status === 202 ? 'invited' : 'added'
}

export async function acceptWorkspaceInvitation(email: string, token: string): Promise<void> {
  const response = await fetch('/v1/auth/workspace/invitations/accept', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, token }),
  })
  if (!response.ok) throw new Error(await errorCode(response))
}

export async function setWorkspaceMemberRole(id: string, role: Exclude<WorkspaceRole, 'owner'>): Promise<void> {
  const response = await fetch(`/v1/auth/workspace/members/${encodeURIComponent(id)}/role`, {
    method: 'PUT',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ role }),
  })
  if (!response.ok) throw new Error(await errorCode(response))
}

async function errorCode(response: Response): Promise<string> {
  const body: unknown = await response.json().catch(() => null)
  return isRecord(body) && typeof body.error === 'string' ? body.error : 'request_failed'
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}
