package dxcc

import (
	"log"
	"time"

	"github.com/ftl/hamradio/callsign"
	"github.com/ftl/hamradio/dxcc"
	"github.com/ftl/hellocontest/core/model"
)

type Prefix = dxcc.Prefix

func New() *Finder {
	result := newLoadingFinder(fallbackPrefixes())

	go func() {
		entities := setupEntities()
		if entities == nil {
			log.Print("DXCC prefix database unavailable")
			return
		}
		result.entities = entities
		log.Print("DXCC prefix database available")
		close(result.available)
	}()

	return result
}

func newLoadingFinder(fallback callsign.PrefixDatabase) *Finder {
	result := &Finder{
		available: make(chan struct{}),
	}
	result.parser = callsign.NewParser(NewCallsignPrefixes(result, fallback))
	return result
}

func NewFromFile(filename string) (*Finder, error) {
	entities, err := dxcc.LoadLocal(filename)
	if err != nil {
		return nil, err
	}
	return newFinder(entities), nil
}

func newFinder(entities *dxcc.Prefixes) *Finder {
	result := newLoadingFinder(entities)
	result.entities = entities
	close(result.available)
	return result
}

// Finder is thread-safe.
type Finder struct {
	entities          *dxcc.Prefixes
	parser            *callsign.Parser
	available         chan struct{}
	onlyARRLCompliant bool
}

func (f *Finder) Available() bool {
	select {
	case <-f.available:
		return true
	default:
		return false
	}
}

func (f *Finder) WhenAvailable(callback func()) {
	go func() {
		<-f.available
		callback()
	}()
}

func (f *Finder) WaitUntilAvailable(timeout time.Duration) bool {
	select {
	case <-f.available:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (f *Finder) ContestChanged(contest model.Contest) {
	if contest.Definition == nil {
		f.onlyARRLCompliant = false
		return
	}
	f.onlyARRLCompliant = contest.Definition.ARRLCountryList
}

func (f *Finder) Find(s string) (entity dxcc.Prefix, found bool) {
	if entities := f.FindAll(s); len(entities) > 0 {
		entity = entities[0]
		found = true
	}
	return
}

func (f *Finder) Prefixes() *dxcc.Prefixes {
	return f.entities
}

func (f *Finder) Parser() *callsign.Parser {
	return f.parser
}

func (f *Finder) FindAll(s string) []dxcc.Prefix {
	if f.entities == nil {
		return []dxcc.Prefix{}
	}
	if call, err := f.parser.Parse(s); err == nil {
		return f.findEntity(call)
	}
	return f.findPrefix(s)
}

func (f *Finder) findEntity(call callsign.Callsign) []dxcc.Prefix {
	var result []dxcc.Prefix
	if f.onlyARRLCompliant {
		result, _ = f.parser.EntityARRLCompliant(call)
	} else {
		result, _ = f.parser.Entity(call)
	}
	return result
}

func (f *Finder) findPrefix(s string) []dxcc.Prefix {
	var result []dxcc.Prefix
	if f.onlyARRLCompliant {
		result, _ = f.entities.FindARRLCompliant(s)
	} else {
		result, _ = f.entities.Find(s)
	}
	return result
}

func fallbackPrefixes() *dxcc.Prefixes {
	result, _, err := dxcc.DefaultPrefixes(false)
	if err != nil {
		log.Printf("Cannot load the fallback DXCC prefixes: %v", err)
		return dxcc.NewPrefixes()
	}
	return result
}

func setupEntities() *dxcc.Prefixes {
	localFilename, err := dxcc.LocalFilename()
	if err != nil {
		log.Print(err)
		return nil
	}
	updated, err := dxcc.Update(dxcc.DefaultURL, localFilename)
	if err != nil {
		log.Printf("update of local copy of DXCC prefixes failed: %v", err)
	}
	if updated {
		log.Printf("updated local copy of DXCC prefixes: %v", localFilename)
	}

	result, err := dxcc.LoadLocal(localFilename)
	if err != nil {
		log.Printf("cannot load DXCC prefixes: %v", err)
		return nil
	}
	return result
}
