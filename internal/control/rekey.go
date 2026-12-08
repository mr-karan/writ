package control

import (
	"context"
	"fmt"
)

type SealedKind string

const (
	SealedState     SealedKind = "HTTP state"
	SealedPlan      SealedKind = "saved plans"
	SealedStateSet  SealedKind = "HTTP secret sets"
	SealedSerialSet SealedKind = "S3 secret sets"
)

type SealedBlob struct {
	Env, Stack, Ref, PlanID, Lineage string
	Version                          int64
	Sealed                           []byte
}

// SealedEnvironments finds data for environments that may have been removed
// from the server config.
func (s *Store) SealedEnvironments(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT env FROM tfstate_versions
		UNION SELECT env FROM plans WHERE tofu_state IS NOT NULL AND saved IS NOT NULL
		UNION SELECT env FROM state_serials WHERE index_secrets IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var envs []string
	for rows.Next() {
		var env string
		if err := rows.Scan(&env); err != nil {
			return nil, err
		}
		envs = append(envs, env)
	}
	return envs, rows.Err()
}

const sealedBatchSize = 16

// VisitSealed closes each batch's query before calling visit. The visitor
// can then update rows without pinning a read transaction or snapshot.
func (s *Store) VisitSealed(ctx context.Context, kind SealedKind, env string, visit func(SealedBlob)) error {
	after := SealedBlob{Env: env}
	for {
		batch, err := s.sealedBatch(ctx, kind, after)
		if err != nil {
			return err
		}
		for _, blob := range batch {
			visit(blob)
		}
		if len(batch) < sealedBatchSize {
			return nil
		}
		after = batch[len(batch)-1]
	}
}

func (s *Store) sealedBatch(ctx context.Context, kind SealedKind, after SealedBlob) ([]SealedBlob, error) {
	query, args, err := sealedQuery(kind, after)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query+" LIMIT ?", append(args, sealedBatchSize)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batch []SealedBlob
	for rows.Next() {
		b := SealedBlob{Env: after.Env}
		if err := rows.Scan(&b.Stack, &b.Ref, &b.PlanID, &b.Lineage, &b.Version, &b.Sealed); err != nil {
			return nil, err
		}
		batch = append(batch, b)
	}
	return batch, rows.Err()
}

func sealedQuery(kind SealedKind, b SealedBlob) (string, []any, error) {
	switch kind {
	case SealedState, SealedStateSet:
		column := "sealed"
		if kind == SealedStateSet {
			column = "index_secrets"
		}
		return `SELECT stack, '', '', '', version, ` + column + ` FROM tfstate_versions
			WHERE env = ? AND (stack, version) > (?, ?) AND ` + column + ` IS NOT NULL
			ORDER BY stack, version`, []any{b.Env, b.Stack, b.Version}, nil
	case SealedPlan:
		// tofu_state distinguishes OpenTofu plans from archived plans of
		// Writ's retired language, which used a different format.
		return `SELECT stack, ref, COALESCE(id, ''), '', 0, saved FROM plans
			WHERE env = ? AND ref > ? AND tofu_state IS NOT NULL AND saved IS NOT NULL
			ORDER BY ref`, []any{b.Env, b.Ref}, nil
	case SealedSerialSet:
		return `SELECT stack, '', '', lineage, serial, index_secrets FROM state_serials
			WHERE env = ? AND (stack, lineage, serial) > (?, ?, ?) AND index_secrets IS NOT NULL
			ORDER BY stack, lineage, serial`, []any{b.Env, b.Stack, b.Lineage, b.Version}, nil
	default:
		return "", nil, fmt.Errorf("unknown sealed data kind %q", kind)
	}
}

// ReplaceSealed swaps the ciphertext only if the row still has the bytes
// read by VisitSealed. False means a concurrent writer changed or removed it.
func (s *Store) ReplaceSealed(ctx context.Context, kind SealedKind, b SealedBlob, replacement []byte) (bool, error) {
	var query string
	var args []any
	switch kind {
	case SealedState:
		query = `UPDATE tfstate_versions SET sealed = ? WHERE env = ? AND stack = ? AND version = ? AND sealed = ?`
		args = []any{replacement, b.Env, b.Stack, b.Version, b.Sealed}
	case SealedPlan:
		query = `UPDATE plans SET saved = ? WHERE ref = ? AND env = ? AND stack = ? AND id = ? AND saved = ?`
		args = []any{replacement, b.Ref, b.Env, b.Stack, b.PlanID, b.Sealed}
	case SealedStateSet:
		query = `UPDATE tfstate_versions SET index_secrets = ? WHERE env = ? AND stack = ? AND version = ? AND index_secrets = ?`
		args = []any{replacement, b.Env, b.Stack, b.Version, b.Sealed}
	case SealedSerialSet:
		query = `UPDATE state_serials SET index_secrets = ? WHERE env = ? AND stack = ? AND lineage = ? AND serial = ? AND index_secrets = ?`
		args = []any{replacement, b.Env, b.Stack, b.Lineage, b.Version, b.Sealed}
	default:
		return false, fmt.Errorf("unknown sealed data kind %q", kind)
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
