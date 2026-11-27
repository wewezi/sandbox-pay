package httpx

import "context"

type projectScopeKey struct{}
type sessionIDKey struct{}

// nil 表示全局访问；非 nil 的空切片表示无项目权限。
func WithProjectScope(ctx context.Context, ids []int64) context.Context {
	return context.WithValue(ctx, projectScopeKey{}, ids)
}
func ProjectScope(ctx context.Context) []int64 {
	ids, _ := ctx.Value(projectScopeKey{}).([]int64)
	return ids
}
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionIDKey{}, id)
}
func SessionID(ctx context.Context) string { id, _ := ctx.Value(sessionIDKey{}).(string); return id }
