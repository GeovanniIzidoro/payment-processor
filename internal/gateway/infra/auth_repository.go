package infra

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AuthRepository struct {
	pool *pgxpool.Pool
}

func NewAuthRepository(pool *pgxpool.Pool) *AuthRepository {
	return &AuthRepository{pool: pool}
}

func (r *AuthRepository) CreateUser(ctx context.Context, firstName, lastName, email, passwordHash string) (domain.User, error) {
	var user domain.User
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("begin user registration: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.QueryRow(ctx, `
		INSERT INTO gateway_users (first_name, last_name, email, password_hash)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text, first_name, last_name, email, false, created_at
	`, firstName, lastName, email, passwordHash).Scan(
		&user.ID,
		&user.FirstName,
		&user.LastName,
		&user.Email,
		&user.EmailVerified,
		&user.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.User{}, domain.ErrEmailTaken
		}
		return domain.User{}, fmt.Errorf("insert user: %w", err)
	}
	// Unowned legacy workspaces stay isolated. New identities always receive
	// a fresh workspace so signup cannot expose records from before tenancy.
	err = tx.QueryRow(ctx, `
		INSERT INTO workspaces (name, owner_user_id)
		VALUES ($1, $2)
		RETURNING id::text
	`, firstName+" workspace", user.ID).Scan(&user.WorkspaceID)
	if err != nil {
		return domain.User{}, fmt.Errorf("create personal workspace: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO workspace_memberships (workspace_id, user_id, role)
		VALUES ($1, $2, 'owner')
	`, user.WorkspaceID, user.ID); err != nil {
		return domain.User{}, fmt.Errorf("add workspace owner: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_users SET active_workspace_id = $2 WHERE id = $1`, user.ID, user.WorkspaceID); err != nil {
		return domain.User{}, fmt.Errorf("select initial workspace: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("commit user registration: %w", err)
	}
	user.Role = "owner"
	return user, nil
}

func (r *AuthRepository) CredentialsByEmail(ctx context.Context, email string) (domain.Credentials, error) {
	var credentials domain.Credentials
	err := r.pool.QueryRow(ctx, `
		SELECT u.id::text,
		       COALESCE((SELECT wm.workspace_id::text
		                 FROM workspace_memberships wm
		                 JOIN workspaces w ON w.id = wm.workspace_id
		                 WHERE wm.user_id = u.id
	                 ORDER BY CASE WHEN wm.workspace_id = u.active_workspace_id THEN 0 ELSE 1 END, CASE wm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, w.created_at, w.id LIMIT 1), ''),
	       COALESCE((SELECT wm.role
	                 FROM workspace_memberships wm
	                 JOIN workspaces w ON w.id = wm.workspace_id
	                 WHERE wm.user_id = u.id
	                 ORDER BY CASE WHEN wm.workspace_id = u.active_workspace_id THEN 0 ELSE 1 END, CASE wm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, w.created_at, w.id LIMIT 1), ''),
		       first_name, last_name, email,
		       email_verified_at IS NOT NULL, created_at, password_hash
		FROM gateway_users u
		WHERE email = $1
	`, email).Scan(
		&credentials.User.ID,
		&credentials.User.WorkspaceID,
		&credentials.User.Role,
		&credentials.User.FirstName,
		&credentials.User.LastName,
		&credentials.User.Email,
		&credentials.User.EmailVerified,
		&credentials.User.CreatedAt,
		&credentials.PasswordHash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Credentials{}, domain.ErrUserNotFound
	}
	if err != nil {
		return domain.Credentials{}, fmt.Errorf("select credentials: %w", err)
	}
	return credentials, nil
}

func (r *AuthRepository) UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (domain.User, error) {
	var user domain.User
	err := r.pool.QueryRow(ctx, `
		SELECT u.id::text,
		       COALESCE((SELECT wm.workspace_id::text
		                 FROM workspace_memberships wm
		                 JOIN workspaces w ON w.id = wm.workspace_id
		                 WHERE wm.user_id = u.id
		                 ORDER BY CASE WHEN wm.workspace_id = u.active_workspace_id THEN 0 ELSE 1 END, CASE wm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, w.created_at, w.id LIMIT 1), ''),
	       COALESCE((SELECT wm.role
	                 FROM workspace_memberships wm
	                 JOIN workspaces w ON w.id = wm.workspace_id
	                 WHERE wm.user_id = u.id
	                 ORDER BY CASE WHEN wm.workspace_id = u.active_workspace_id THEN 0 ELSE 1 END, CASE wm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, w.created_at, w.id LIMIT 1), ''),
		       u.first_name, u.last_name, u.email,
		       u.email_verified_at IS NOT NULL, u.created_at
		FROM gateway_sessions s
		JOIN gateway_users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > $2
	`, tokenHash, now).Scan(
		&user.ID,
		&user.WorkspaceID,
		&user.Role,
		&user.FirstName,
		&user.LastName,
		&user.Email,
		&user.EmailVerified,
		&user.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrInvalidSession
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("select session user: %w", err)
	}
	return user, nil
}

func (r *AuthRepository) HasWorkspaceAccess(ctx context.Context, userID, workspaceID string) (bool, error) {
	var allowed bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM workspace_memberships
			WHERE user_id = $1 AND workspace_id = $2
		)
	`, userID, workspaceID).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check workspace membership: %w", err)
	}
	return allowed, nil
}

func (r *AuthRepository) WorkspaceRole(ctx context.Context, userID, workspaceID string) (string, bool, error) {
	var role string
	err := r.pool.QueryRow(ctx, `SELECT role FROM workspace_memberships WHERE user_id = $1 AND workspace_id = $2`, userID, workspaceID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read workspace role: %w", err)
	}
	return role, true, nil
}

func (r *AuthRepository) ListWorkspaceMembers(ctx context.Context, workspaceID string) ([]domain.WorkspaceMember, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT u.id::text, u.first_name, u.last_name, u.email, wm.role, wm.created_at
		FROM workspace_memberships wm JOIN gateway_users u ON u.id = wm.user_id
		WHERE wm.workspace_id = $1
		ORDER BY CASE wm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, u.email
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list workspace members: %w", err)
	}
	defer rows.Close()
	members := make([]domain.WorkspaceMember, 0)
	for rows.Next() {
		var member domain.WorkspaceMember
		if err := rows.Scan(&member.UserID, &member.FirstName, &member.LastName, &member.Email, &member.Role, &member.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan workspace member: %w", err)
		}
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate workspace members: %w", err)
	}
	return members, nil
}

func (r *AuthRepository) SetWorkspaceMemberRole(ctx context.Context, workspaceID, actorID, targetID, role string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin workspace role update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var previousRole string
	err = tx.QueryRow(ctx, `SELECT role FROM workspace_memberships WHERE workspace_id = $1 AND user_id = $2 FOR UPDATE`, workspaceID, targetID).Scan(&previousRole)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := tx.Exec(ctx, `INSERT INTO workspace_memberships (workspace_id, user_id, role) VALUES ($1, $2, $3)`, workspaceID, targetID, role); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23503" {
				return domain.ErrUserNotFound
			}
			return fmt.Errorf("add workspace member: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("load workspace member role: %w", err)
	} else {
		if previousRole == "owner" {
			return domain.ErrWorkspaceOwnerRole
		}
		if _, err := tx.Exec(ctx, `UPDATE workspace_memberships SET role = $3 WHERE workspace_id = $1 AND user_id = $2`, workspaceID, targetID, role); err != nil {
			return fmt.Errorf("update workspace member role: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO workspace_access_audit (workspace_id, actor_user_id, subject_user_id, previous_role, new_role)
		VALUES ($1, $2, $3, $4, $5)
	`, workspaceID, actorID, targetID, previousRole, role); err != nil {
		return fmt.Errorf("audit workspace role change: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit workspace role update: %w", err)
	}
	return nil
}

func (r *AuthRepository) AddWorkspaceMemberByEmail(ctx context.Context, workspaceID, actorID, email, role string) error {
	var userID string
	err := r.pool.QueryRow(ctx, `SELECT id::text FROM gateway_users WHERE lower(email) = lower($1) AND email_verified_at IS NOT NULL`, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("find workspace member by email: %w", err)
	}
	return r.SetWorkspaceMemberRole(ctx, workspaceID, actorID, userID, role)
}

func (r *AuthRepository) CreateWorkspaceInvitation(ctx context.Context, workspaceID, actorID, email, role, token string, tokenHash []byte, expiresAt time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin workspace invitation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var inviteID string
	if _, err := tx.Exec(ctx, `WITH replaced AS (UPDATE workspace_invitations SET status='cancelled',updated_at=now() WHERE workspace_id=$1 AND lower(invited_email)=lower($2) AND status='pending' RETURNING id,workspace_id,created_by) INSERT INTO workspace_invitation_audit(invitation_id,workspace_id,actor_user_id,event) SELECT id,workspace_id,created_by,'cancelled' FROM replaced`, workspaceID, email); err != nil {
		return fmt.Errorf("replace pending workspace invitation: %w", err)
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO workspace_invitations (workspace_id, invited_email, role, token_hash, created_by, expires_at)
		VALUES ($1, lower($2), $3, $4, $5, $6) RETURNING id::text
	`, workspaceID, email, role, tokenHash, actorID, expiresAt).Scan(&inviteID); err != nil {
		return fmt.Errorf("insert workspace invitation: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO auth_email_outbox(invitation_id,recipient,token,role) VALUES($1,$2,$3,$4)`, inviteID, email, token, role); err != nil {
		return fmt.Errorf("queue invitation email: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit workspace invitation: %w", err)
	}
	return nil
}

func (r *AuthRepository) AcceptWorkspaceInvitation(ctx context.Context, email string, tokenHash []byte, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin workspace invitation acceptance: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var workspaceID, invitedEmail, role, actorID string
	err = tx.QueryRow(ctx, `
		SELECT workspace_id::text, invited_email, role, created_by::text
		FROM workspace_invitations
		WHERE token_hash = $1 AND status='pending' AND expires_at > $2
		FOR UPDATE
	`, tokenHash, now).Scan(&workspaceID, &invitedEmail, &role, &actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrInvalidWorkspaceInvitation
	}
	if err != nil {
		return fmt.Errorf("load workspace invitation: %w", err)
	}
	if !strings.EqualFold(invitedEmail, email) {
		return domain.ErrInvalidWorkspaceInvitation
	}
	var userID string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM gateway_users
		WHERE lower(email) = lower($1) AND email_verified_at IS NOT NULL
	`, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrWorkspaceInviteeNotReady
	}
	if err != nil {
		return fmt.Errorf("find verified workspace invitee: %w", err)
	}
	result, err := tx.Exec(ctx, `
		INSERT INTO workspace_memberships (workspace_id, user_id, role)
		VALUES ($1, $2, $3) ON CONFLICT (workspace_id, user_id) DO NOTHING
	`, workspaceID, userID, role)
	if err != nil {
		return fmt.Errorf("add invited workspace member: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_users SET active_workspace_id = $2 WHERE id = $1`, userID, workspaceID); err != nil {
		return fmt.Errorf("select invited workspace: %w", err)
	}
	if result.RowsAffected() > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO workspace_access_audit (workspace_id, actor_user_id, subject_user_id, previous_role, new_role)
			VALUES ($1, $2, $3, '', $4)
		`, workspaceID, actorID, userID, role); err != nil {
			return fmt.Errorf("audit workspace invitation acceptance: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE workspace_invitations SET accepted_at=$2,status='accepted',updated_at=$2 WHERE token_hash=$1`, tokenHash, now); err != nil {
		return fmt.Errorf("mark workspace invitation accepted: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO workspace_invitation_audit(invitation_id,workspace_id,actor_user_id,event) SELECT id,workspace_id,$2,'accepted' FROM workspace_invitations WHERE token_hash=$1`, tokenHash, userID); err != nil {
		return fmt.Errorf("audit accepted invitation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit workspace invitation acceptance: %w", err)
	}
	return nil
}

func (r *AuthRepository) ListWorkspaceInvitations(ctx context.Context, workspaceID string, now time.Time) ([]domain.WorkspaceInvitation, error) {
	if _, err := r.pool.Exec(ctx, `WITH expired AS (UPDATE workspace_invitations SET status='expired',updated_at=$2 WHERE workspace_id=$1 AND status='pending' AND expires_at<=$2 RETURNING id,workspace_id,created_by) INSERT INTO workspace_invitation_audit(invitation_id,workspace_id,actor_user_id,event) SELECT id,workspace_id,created_by,'expired' FROM expired`, workspaceID, now); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,invited_email,role,status,created_at,expires_at FROM workspace_invitations WHERE workspace_id=$1 AND status='pending' ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.WorkspaceInvitation, 0)
	for rows.Next() {
		var item domain.WorkspaceInvitation
		if err := rows.Scan(&item.ID, &item.Email, &item.Role, &item.Status, &item.CreatedAt, &item.ExpiresAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *AuthRepository) CancelWorkspaceInvitation(ctx context.Context, workspaceID, actorID, id string, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var email string
	err = tx.QueryRow(ctx, `UPDATE workspace_invitations SET status='cancelled',updated_at=$3 WHERE id=$1 AND workspace_id=$2 AND status='pending' AND expires_at>$3 RETURNING invited_email`, id, workspaceID, now).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrInvalidWorkspaceInvitation
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO workspace_invitation_audit(invitation_id,workspace_id,actor_user_id,event) VALUES($1,$2,$3,'cancelled')`, id, workspaceID, actorID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *AuthRepository) QueueWorkspaceInvitationResend(ctx context.Context, workspaceID, actorID, id, token string, hash []byte, now, expires time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var email, role string
	err = tx.QueryRow(ctx, `UPDATE workspace_invitations SET token_hash=$3,expires_at=$4,updated_at=$5,delivered_at=NULL WHERE id=$1 AND workspace_id=$2 AND status='pending' AND expires_at>$5 RETURNING invited_email,role`, id, workspaceID, hash, expires, now).Scan(&email, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrInvalidWorkspaceInvitation
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO auth_email_outbox(invitation_id,recipient,token,role) VALUES($1,$2,$3,$4)`, id, email, token, role); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO workspace_invitation_audit(invitation_id,workspace_id,actor_user_id,event) VALUES($1,$2,$3,'resent')`, id, workspaceID, actorID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *AuthRepository) DeliverWorkspaceInvitationOutbox(ctx context.Context, mailer *SMTPMailer) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	var invitationID, email, token, role string
	err = tx.QueryRow(ctx, `SELECT id,invitation_id::text,recipient,token,role FROM auth_email_outbox WHERE sent_at IS NULL AND available_at<=now() AND (claimed_at IS NULL OR claimed_at<now()-interval '2 minutes') ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id, &invitationID, &email, &token, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE auth_email_outbox SET claimed_at=now(),attempts=attempts+1 WHERE id=$1`, id); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	if err = mailer.SendWorkspaceInvitation(ctx, email, token, role); err != nil {
		_, _ = r.pool.Exec(ctx, `UPDATE auth_email_outbox SET claimed_at=NULL,available_at=now()+LEAST(interval '1 hour',interval '5 seconds'*power(2,LEAST(attempts,9))),last_error=$2 WHERE id=$1`, id, err.Error())
		return err
	}
	if _, err = r.pool.Exec(ctx, `UPDATE auth_email_outbox SET sent_at=now(),claimed_at=NULL,token='' WHERE id=$1`, id); err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE workspace_invitations SET delivered_at=now(),updated_at=now() WHERE id=$1`, invitationID)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO workspace_invitation_audit(invitation_id,workspace_id,actor_user_id,event) SELECT id,workspace_id,created_by,'sent' FROM workspace_invitations WHERE id=$1`, invitationID)
	return err
}

func (r *AuthRepository) CreateSession(ctx context.Context, userID string, tokenHash []byte, expiresAt time.Time) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM gateway_sessions WHERE expires_at <= now()`); err != nil {
		return fmt.Errorf("delete expired sessions: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO gateway_sessions (user_id, token_hash, expires_at)
		VALUES ($1, $2, $3)
	`, userID, tokenHash, expiresAt); err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

func (r *AuthRepository) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM gateway_sessions WHERE token_hash = $1`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (r *AuthRepository) CreateEmailVerification(ctx context.Context, userID string, tokenHash []byte, expiresAt time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin email verification transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		DELETE FROM gateway_email_verification_tokens
		WHERE user_id = $1 AND used_at IS NULL
	`, userID); err != nil {
		return fmt.Errorf("replace email verification token: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_email_verification_tokens (user_id, token_hash, expires_at)
		VALUES ($1, $2, $3)
	`, userID, tokenHash, expiresAt); err != nil {
		return fmt.Errorf("insert email verification token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit email verification token: %w", err)
	}
	return nil
}

func (r *AuthRepository) VerifyEmail(ctx context.Context, tokenHash []byte, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin email verification transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var userID string
	err = tx.QueryRow(ctx, `
		SELECT user_id::text
		FROM gateway_email_verification_tokens
		WHERE token_hash = $1 AND expires_at > $2 AND used_at IS NULL
		FOR UPDATE
	`, tokenHash, now).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrInvalidEmailToken
	}
	if err != nil {
		return fmt.Errorf("select email verification token: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_users SET email_verified_at = $2 WHERE id = $1`, userID, now); err != nil {
		return fmt.Errorf("verify user email: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_email_verification_tokens SET used_at = $2 WHERE token_hash = $1`, tokenHash, now); err != nil {
		return fmt.Errorf("mark email verification token used: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit email verification: %w", err)
	}
	return nil
}

func (r *AuthRepository) MarkEmailVerified(ctx context.Context, userID string, now time.Time) error {
	if _, err := r.pool.Exec(ctx, `
		UPDATE gateway_users
		SET email_verified_at = COALESCE(email_verified_at, $2)
		WHERE id = $1
	`, userID, now); err != nil {
		return fmt.Errorf("mark user email verified: %w", err)
	}
	return nil
}

func (r *AuthRepository) DeleteUnverifiedUser(ctx context.Context, userID string) error {
	if _, err := r.pool.Exec(ctx, `
		DELETE FROM gateway_users
		WHERE id = $1 AND email_verified_at IS NULL
	`, userID); err != nil {
		return fmt.Errorf("delete unverified user: %w", err)
	}
	return nil
}

func (r *AuthRepository) CreatePasswordReset(ctx context.Context, userID string, tokenHash []byte, expiresAt time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin password reset transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		DELETE FROM gateway_password_reset_tokens
		WHERE user_id = $1 AND used_at IS NULL
	`, userID); err != nil {
		return fmt.Errorf("replace password reset token: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_password_reset_tokens (user_id, token_hash, expires_at)
		VALUES ($1, $2, $3)
	`, userID, tokenHash, expiresAt); err != nil {
		return fmt.Errorf("insert password reset token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit password reset token: %w", err)
	}
	return nil
}

func (r *AuthRepository) ResetPassword(ctx context.Context, tokenHash []byte, passwordHash string, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin password reset transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var userID string
	err = tx.QueryRow(ctx, `
		SELECT user_id::text
		FROM gateway_password_reset_tokens
		WHERE token_hash = $1 AND expires_at > $2 AND used_at IS NULL
		FOR UPDATE
	`, tokenHash, now).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrInvalidResetToken
	}
	if err != nil {
		return fmt.Errorf("select password reset token: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_users SET password_hash = $2 WHERE id = $1`, userID, passwordHash); err != nil {
		return fmt.Errorf("update password hash: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE gateway_password_reset_tokens
		SET used_at = $2
		WHERE user_id = $1 AND used_at IS NULL
	`, userID, now); err != nil {
		return fmt.Errorf("mark reset tokens used: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM gateway_sessions WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("revoke user sessions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit password reset: %w", err)
	}
	return nil
}
