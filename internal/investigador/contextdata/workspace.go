package contextdata

import "context"

type workspaceIDKey struct{}

func WithWorkspaceID(ctx context.Context, workspaceID string) context.Context {
	return context.WithValue(ctx, workspaceIDKey{}, workspaceID)
}

func WorkspaceID(ctx context.Context) string {
	workspaceID, _ := ctx.Value(workspaceIDKey{}).(string)
	return workspaceID
}
