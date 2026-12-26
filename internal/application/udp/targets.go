package udpapp

import (
	"github.com/f0reth/Wirexa/internal/application/ordered"
	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
)

// NewTargets は、保存した送信先を扱うサービスを生成する。
func NewTargets(repo cmn.OrderedRepository[domain.Target]) *ordered.Service[domain.Target] {
	return ordered.New(repo, func(t *domain.Target) *string { return &t.ID }, (*domain.Target).Validate)
}
