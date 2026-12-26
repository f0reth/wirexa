package mqttapp

import (
	"github.com/f0reth/Wirexa/internal/application/ordered"
	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

// NewProfiles は、保存した接続先を扱うサービスを生成する。
func NewProfiles(repo cmn.OrderedRepository[domain.Profile]) *ordered.Service[domain.Profile] {
	return ordered.New(repo, func(p *domain.Profile) *string { return &p.ID }, (*domain.Profile).Validate)
}

// NewPresets は、保存した発行の内容を扱うサービスを生成する。
func NewPresets(repo cmn.OrderedRepository[domain.Preset]) *ordered.Service[domain.Preset] {
	return ordered.New(repo, func(p *domain.Preset) *string { return &p.ID }, (*domain.Preset).Validate)
}
