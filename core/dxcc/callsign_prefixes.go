package dxcc

import (
	"github.com/ftl/hamradio/callsign"
	"github.com/ftl/hamradio/dxcc"
)

type PrefixSource interface {
	Available() bool
	Prefixes() *dxcc.Prefixes
}

type CallsignPrefixes struct {
	source   PrefixSource
	fallback callsign.PrefixDatabase
}

func NewCallsignPrefixes(source PrefixSource, fallback callsign.PrefixDatabase) *CallsignPrefixes {
	return &CallsignPrefixes{source: source, fallback: fallback}
}

func (p *CallsignPrefixes) Lookup(part string) (dxcc.MatchClass, []dxcc.Prefix) {
	return p.current().Lookup(part)
}

func (p *CallsignPrefixes) Find(s string) ([]dxcc.Prefix, bool) {
	return p.current().Find(s)
}

func (p *CallsignPrefixes) FindARRLCompliant(s string) ([]dxcc.Prefix, bool) {
	return p.current().FindARRLCompliant(s)
}

func (p *CallsignPrefixes) current() callsign.PrefixDatabase {
	if p.source.Available() {
		return p.source.Prefixes()
	}
	return p.fallback
}
