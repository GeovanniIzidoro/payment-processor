package contextdata

import "context"

type workspaceIDKey struct{}
type clientIPKey struct{}

func WithWorkspaceID(ctx context.Context, workspaceID string) context.Context {
	return context.WithValue(ctx, workspaceIDKey{}, workspaceID)
}

func WorkspaceID(ctx context.Context) string {
	workspaceID, _ := ctx.Value(workspaceIDKey{}).(string)
	return workspaceID
}

func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}
