package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // 纯 Go 驱动，注册 "sqlite"
)

// executor 统一数据库与事务的查询接口；事务内操作必须使用同一连接。
type executor interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Store 管理 SQLite 连接与各表仓库，业务写事务在主连接上串行执行。
type Store struct {
	db   *sql.DB
	path string

	Orders    *OrdersRepo
	ApiKeys   *ApiKeysRepo
	Groups    *GroupsRepo
	Notifies  *NotifyRepo
	Users     *UsersRepo
	Refunds   *RefundRepo
	UsageLogs *UsageRepo
}

// Open 打开（必要时建表）数据库。
//
// dbFile 相对路径按 packageRoot 解析，留空用 data/sandbox-pay.db。
func Open(dbFile, packageRoot string) (*Store, error) {
	path, err := resolvePath(dbFile, packageRoot)
	if err != nil {
		return nil, err
	}

	// WAL 允许读写并行；外键约束保证删除时正确处理关联记录。
	uri, err := sqliteFileURI(path)
	if err != nil {
		return nil, err
	}
	dsn := uri + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// 主连接限制为一个，避免并发写入争用；导出使用独立只读连接。
	conn.SetMaxOpenConns(1)

	if _, err := conn.Exec(schemaSQL); err != nil {
		conn.Close()
		return nil, fmt.Errorf("建表失败: %w", err)
	}
	if err := migrate(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("数据库升级失败: %w", err)
	}
	store := newStore(conn)
	store.path = path
	return store, nil
}

func newStore(conn *sql.DB) *Store {
	s := &Store{db: conn}
	s.bind()
	return s
}

func (s *Store) bind() {
	s.Orders = &OrdersRepo{ex: s.db}
	s.ApiKeys = &ApiKeysRepo{ex: s.db}
	s.Groups = &GroupsRepo{ex: s.db}
	s.Notifies = &NotifyRepo{ex: s.db}
	s.Users = &UsersRepo{ex: s.db}
	s.Refunds = &RefundRepo{ex: s.db}
	s.UsageLogs = &UsageRepo{ex: s.db}
}

// resolvePath 解析库文件路径并确保目录存在。
func resolvePath(raw, packageRoot string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "data/sandbox-pay.db"
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(packageRoot, raw)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, nil
}

// Close 关闭数据库连接。
func (s *Store) Close() error { return s.db.Close() }

// Do 在写事务里跑 fn。任一步出错就回滚，错误原样返回。
//
// 回调同步做完读、状态变更和通知入队；网络投递留在事务外。
func (s *Store) Do(fn func(tx *TxScope) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	scope := transactionScope(tx)
	if err := fn(scope); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func transactionScope(tx *sql.Tx) *TxScope {
	return &TxScope{
		Orders:    &OrdersRepo{ex: tx},
		ApiKeys:   &ApiKeysRepo{ex: tx},
		Groups:    &GroupsRepo{ex: tx},
		Notifies:  &NotifyRepo{ex: tx},
		Users:     &UsersRepo{ex: tx},
		Refunds:   &RefundRepo{ex: tx},
		UsageLogs: &UsageRepo{ex: tx},
	}
}

// TxScope 事务内的各表 repo，全部绑定到同一个 Tx。
type TxScope struct {
	Orders    *OrdersRepo
	ApiKeys   *ApiKeysRepo
	Groups    *GroupsRepo
	Notifies  *NotifyRepo
	Users     *UsersRepo
	Refunds   *RefundRepo
	UsageLogs *UsageRepo
}

// Runner 是业务服务使用的事务接口。
type Runner interface {
	Do(fn func(tx *TxScope) error) error
}

// Where 把若干「条件 / 参数」累积成 WHERE 子句。
type Where struct {
	clauses []string
	args    []any
}

// Add 追加一个条件。
func (w *Where) Add(clause string, args ...any) {
	w.clauses = append(w.clauses, clause)
	w.args = append(w.args, args...)
}

// AddIf 忽略 nil 和空字符串，保留数字 0。
// 接口中的 typed-nil 指针需单独识别，避免绑定为 NULL 而误过滤所有记录。
func (w *Where) AddIf(cond any, clause string, args ...any) {
	switch v := cond.(type) {
	case nil:
		return
	case string:
		if v == "" {
			return
		}
	case *string:
		if v == nil || *v == "" {
			return
		}
	case *int:
		if v == nil {
			return
		}
	case *int64:
		if v == nil {
			return
		}
	case *float64:
		if v == nil {
			return
		}
	}
	w.Add(clause, args...)
}

// SQL 空条件返回空串，避免拼出 WHERE 后面没内容的语句。
func (w *Where) SQL() string {
	if len(w.clauses) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.clauses, " AND ")
}

// Args 条件对应的参数。
func (w *Where) Args() []any { return w.args }

// bindValue 把模型值转成可绑定的 SQL 值：time → 文本，bool → 0/1，nil → NULL。
func bindValue(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case time.Time:
		return toSQL(t)
	case bool:
		if t {
			return 1
		}
		return 0
	case int:
		return int64(t)
	case *int:
		if t == nil {
			return nil
		}
		return int64(*t)
	case *string:
		if t == nil {
			return nil
		}
		return *t
	case *float64:
		if t == nil {
			return nil
		}
		return *t
	case *int64:
		if t == nil {
			return nil
		}
		return *t
	case *bool:
		if t == nil {
			return nil
		}
		if *t {
			return 1
		}
		return 0
	default:
		return v
	}
}

// setClause 生成 SET 子句及参数；nil 值写 SQL NULL，updatedAt 由调用方提供。
func setClause(patch map[string]any) (string, []any) {
	if len(patch) == 0 {
		return "", nil
	}
	cols := make([]string, 0, len(patch))
	args := make([]any, 0, len(patch))
	for k, v := range patch {
		cols = append(cols, fmt.Sprintf("%q = ?", k))
		args = append(args, bindValue(v))
	}
	return strings.Join(cols, ", "), args
}
