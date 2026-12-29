package logbook

import (
	"fmt"
	"log"
	"slices"
	"sync"

	"github.com/ftl/conval"
	"github.com/ftl/hamradio/scp"

	"github.com/ftl/hellocontest/core/dxcc"
	"github.com/ftl/hellocontest/core/model"
)

type DXCCEntities interface {
	Available() bool
	Find(string) (dxcc.Prefix, bool)
}

type Logbook struct {
	clock  model.Clock
	writer Writer

	listeners []any

	dataLock          *sync.RWMutex
	qsos              []model.QSO
	sentQTCs          map[model.QSONumber]model.QTC // TODO: better store the QTC series?
	receivedQTCs      []model.QTC                   // TODO: better store QTC series?
	sentQTCSeries     []model.QTCSeries
	receivedQTCSeries map[string]model.QTCSeries
	availableQTCs     []model.QTC
	qtcsSentTo        map[string]int
	qtcsReceivedFrom  map[string]int

	scoreCounter *scoreCounter
	dupes        dupeIndex     // used to find duplicate QSOs for a given callsign, band and mode, according to the contest rules
	worked       dupeIndex     // used to find worked QSOs for a given callsign
	callsigns    *scp.Database // used to find worked callsigns similar to a given string, e.g. for supercheck

	defaultBand model.Band
	defaultMode model.Mode
	bandRule    conval.BandRule
	entities    DXCCEntities
	qtcsEnabled bool

	callsignParser model.CallsignParser
}

func NewLogbook(clock model.Clock, settings model.Settings, entities DXCCEntities, callsignParser model.CallsignParser) *Logbook {
	result := &Logbook{
		clock:          clock,
		writer:         new(nullWriter),
		dataLock:       new(sync.RWMutex),
		scoreCounter:   newScoreCounter(settings, entities, callsignParser),
		dupes:          make(dupeIndex),
		worked:         make(dupeIndex),
		callsigns:      scp.NewDatabase(),
		entities:       entities,
		callsignParser: callsignParser,
	}

	result.clear(1000, 0)

	return result
}

// Settings

/*
The three settings related events arrive in this order:
1. StationChanged
2. ContestChanged
3. SettingsChanged

A refresh needs only be done, if either the station or contest change led to a change in
the scoreCounter. To make sure, the refresh is done only once even if both the station and
the contest have changed, it is done in SettingsChanged, checking scoreCounter.Valid() to
find out, if the refresh actually needs to be done.

ATTENTION: The SettingsChanged event is not emitted when the contest is loaded or created!
In this case, the refresh of the derived data is done explicitly in Logbook.Load.
*/

func (l *Logbook) StationChanged(station model.Station) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()

	l.scoreCounter.StationChanged(station)
}

func (l *Logbook) ContestChanged(contest model.Contest) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()

	l.scoreCounter.ContestChanged(contest)

	l.qtcsEnabled = contest.EnableQTCs
	if contest.Definition != nil {
		if len(contest.Definition.Bands) > 0 {
			l.defaultBand = model.Band(contest.Definition.Bands[0])
		} else {
			l.defaultBand = model.NoBand
		}
		if len(contest.Definition.Modes) > 0 {
			l.defaultMode = fromConvalMode[contest.Definition.Modes[0]]
		} else {
			l.defaultMode = model.NoMode
		}
		l.bandRule = contest.Definition.Scoring.QSOBandRule
	}
}

func (l *Logbook) SettingsChanged(_ model.Settings) {
	if !l.entities.Available() {
		return
	}

	qsos, qtcs, score, refreshed := l.settingsChangedLocked()

	if refreshed {
		l.emitNotificationsAfterRefresh(qsos, qtcs, score)
		l.emitLogbookLoaded()
	}
}

func (l *Logbook) settingsChangedLocked() ([]model.QSO, []model.QTC, model.Score, bool) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()

	if l.scoreCounter.Valid() {
		return nil, nil, model.Score{}, false
	}

	score := l.refreshDerivedData()

	return l.allQSOs(), l.allQTCs(), score, true
}

func (l *Logbook) Valid() bool {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	return l.scoreCounter.Valid()
}

func (l *Logbook) Refresh() {
	qsos, qtcs, score := l.refreshLocked()

	l.emitNotificationsAfterRefresh(qsos, qtcs, score)
	l.emitLogbookLoaded()
}

func (l *Logbook) refreshLocked() ([]model.QSO, []model.QTC, model.Score) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()

	score := l.refreshDerivedData()

	return l.allQSOs(), l.allQTCs(), score
}

// Loading

func (l *Logbook) Load(writer Writer, qsos []model.QSO, qtcs []model.QTC) error {
	loadedQSOs, loadedQTCs, score, err := l.loadLocked(writer, qsos, qtcs)
	if err != nil {
		return err
	}

	l.emitNotificationsAfterRefresh(loadedQSOs, loadedQTCs, score)
	l.emitLogbookLoaded()

	return nil
}

func (l *Logbook) loadLocked(writer Writer, qsos []model.QSO, qtcs []model.QTC) ([]model.QSO, []model.QTC, model.Score, error) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()

	// assign the writer
	l.writer = writer

	// clear
	l.clear(len(qsos)*2, len(qtcs)*2)

	// load the QSOs
	err := l.putQSOs(qsos)
	if err != nil {
		return nil, nil, model.Score{}, err
	}

	// load the QTCs
	err = l.putQTCs(qtcs)
	if err != nil {
		return nil, nil, model.Score{}, err
	}

	// update derived data first, because the QSO scores and duplicate flags might change during the update
	score := l.refreshDerivedData()

	// copy QSOs and QTCs for further processing outside the dataLock
	loadedQSOs := l.allQSOs()
	loadedQTCs := l.allQTCs()

	return loadedQSOs, loadedQTCs, score, nil
}

func (l *Logbook) clear(capQSOs int, capQTCs int) {
	log.Printf("Logbook.clear")
	l.qsos = make([]model.QSO, 0, capQSOs)
	l.sentQTCs = make(map[model.QSONumber]model.QTC, capQTCs)
	l.receivedQTCs = make([]model.QTC, 0, capQTCs)
	l.sentQTCSeries = make([]model.QTCSeries, 0, capQTCs)
	l.receivedQTCSeries = make(map[string]model.QTCSeries, capQTCs)
	l.availableQTCs = make([]model.QTC, 0, capQSOs)
	l.qtcsSentTo = make(map[string]int)
	l.qtcsReceivedFrom = make(map[string]int)
}

func (l *Logbook) putQSOs(qsos []model.QSO) error {
	for _, qso := range qsos {
		err := l.putQSO(qso)
		if err != nil {
			return err
		}
		l.addAvailableQTCForQSO(qso)
	}
	return nil
}

func (l *Logbook) putQSO(qso model.QSO) error {
	if qso.MyNumber <= 0 {
		return fmt.Errorf("Logbook.putQSO: invalid QSO number %d", qso.MyNumber)
	}

	lastNumber := l.lastQSONumber()
	if (lastNumber <= 0) || (qso.MyNumber > lastNumber) {
		l.qsos = append(l.qsos, qso)
		return nil
	}

	index, found := l.findQSOIndex(qso.MyNumber)
	if !found {
		l.qsos = append(l.qsos[:index+1], l.qsos[index:]...)
	}
	l.qsos[index] = qso
	return nil
}

func (l *Logbook) putQTCs(qtcs []model.QTC) error {
	for _, qtc := range qtcs {
		err := l.addQTC(qtc, false)
		if err != nil {
			return err
		}
	}
	return nil
}

// Writing

func (l *Logbook) SetWriter(writer Writer) {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	l.writer = writer
}

func (l *Logbook) WriteAll(writer Writer) error {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	for _, qso := range l.allQSOs() {
		err := writer.WriteQSO(qso)
		if err != nil {
			return err
		}
	}
	for _, qtc := range l.allQTCs() {
		err := writer.WriteQTC(qtc)
		if err != nil {
			return err
		}
	}
	return nil
}

// QSOs

func (l *Logbook) AddQSO(qso model.QSO) {
	qso.LogTimestamp = l.clock.Now()
	qso, score, updatedQSOs, updatedQTCs, err := l.addQSOLocked(qso)
	if err != nil {
		// this must never happen
		panic(err)
	}
	if updatedQSOs != nil {
		l.emitNotificationsAfterRefresh(updatedQSOs, updatedQTCs, score)
		return
	}
	l.emitQSOAdded(qso)
	l.emitScoreChanged(score)
}

func (l *Logbook) addQSOLocked(qso model.QSO) (model.QSO, model.Score, []model.QSO, []model.QTC, error) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()
	if qso.MyNumber <= 0 {
		return model.QSO{}, model.Score{}, nil, nil, fmt.Errorf("Logbook.addQSO: invalid QSO number %d", qso.MyNumber)
	}

	err := l.writer.WriteQSO(qso)
	if err != nil {
		return model.QSO{}, model.Score{}, nil, nil, fmt.Errorf("Logbook.addQSO: %w", err)
	}

	lastNumber := l.lastQSONumber()
	if (lastNumber <= 0) || (qso.MyNumber > lastNumber) {
		qso = l.scoreCounter.AddQSO(qso)
		l.qsos = append(l.qsos, qso)
		l.addDerivedDataForQSO(qso)
		score := l.scoreCounter.Score()
		l.addAvailableQTCForQSO(qso)

		return qso, score, nil, nil, nil
	}

	// find the right index and insert the QSO
	index, found := l.findQSOIndex(qso.MyNumber)
	if found {
		return model.QSO{}, model.Score{}, nil, nil, fmt.Errorf("Logbook.addQSO: a QSO with number %d already exists, cannot be added again, use Logbook.UpdateQSO instead", qso.MyNumber)
	}
	l.qsos = append(l.qsos[:index+1], l.qsos[index:]...)
	l.qsos[index] = qso
	l.addAvailableQTCForQSO(qso)

	// update derived data first, because the inserted QSO might change the score of the QSOs following it in the QSO list
	score := l.refreshDerivedData()

	// copy QSOs and QTCs for further processing outside the dataLock
	updatedQSOs := l.allQSOs()
	updatedQTCs := l.allQTCs()

	return qso, score, updatedQSOs, updatedQTCs, nil
}

func (l *Logbook) lastQSONumber() model.QSONumber {
	lastIndex := len(l.qsos) - 1
	if lastIndex < 0 {
		return 0
	}
	return l.qsos[lastIndex].MyNumber
}

func (l *Logbook) findQSOIndex(number model.QSONumber) (int, bool) {
	low := 0
	high := len(l.qsos) - 1

	for low <= high {
		median := (low + high) / 2

		if l.qsos[median].MyNumber < number {
			low = median + 1
		} else {
			high = median - 1
		}
	}

	if low == len(l.qsos) || l.qsos[low].MyNumber != number {
		return low, false
	}

	return low, true
}

func (l *Logbook) UpdateQSO(qso model.QSO) {
	qso.LogTimestamp = l.clock.Now()
	updatedQSOs, updatedQTCs, score, err := l.updateQSOLocked(qso)
	if err != nil {
		// this must never happen
		panic(err)
	}

	l.emitNotificationsAfterRefresh(updatedQSOs, updatedQTCs, score)
}

func (l *Logbook) updateQSOLocked(qso model.QSO) ([]model.QSO, []model.QTC, model.Score, error) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()
	if qso.MyNumber <= 0 {
		return nil, nil, model.Score{}, fmt.Errorf("Logbook.updateQSO: invalid QSO number %d", qso.MyNumber)
	}

	err := l.writer.WriteQSO(qso)
	if err != nil {
		return nil, nil, model.Score{}, fmt.Errorf("Logbook.updateQSO: %w", err)
	}

	index, found := l.findQSOIndex(qso.MyNumber)
	if !found {
		return nil, nil, model.Score{}, fmt.Errorf("Logbook.updateQSO: the QSO with number %d cannot be found for update, use Logbook.UpdateQSO instead", qso.MyNumber)
	}
	l.qsos[index] = qso

	// update derived data first, because the QSO score might change during the update
	score := l.refreshDerivedData()

	// copy QSOs and QTCs for further processing outside the dataLock
	updatedQSOs := l.allQSOs()
	updatedQTCs := l.allQTCs()

	return updatedQSOs, updatedQTCs, score, nil
}

func (l *Logbook) AllQSOs() []model.QSO {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	return l.allQSOs()
}

func (l *Logbook) allQSOs() []model.QSO {
	result := make([]model.QSO, len(l.qsos))
	copy(result, l.qsos)
	return result
}

func (l *Logbook) NextQSONumber() model.QSONumber {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	return l.lastQSONumber() + 1
}

func (l *Logbook) lastQSOLocked() model.QSO {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	if len(l.qsos) == 0 {
		return model.QSO{
			Band: l.defaultBand,
			Mode: l.defaultMode,
		}
	}
	return l.qsos[len(l.qsos)-1]
}

func (l *Logbook) LastCallsign() model.Callsign {
	return l.lastQSOLocked().Callsign
}

func (l *Logbook) LastBand() model.Band {
	return l.lastQSOLocked().Band
}

func (l *Logbook) LastMode() model.Mode {
	return l.lastQSOLocked().Mode
}

func (l *Logbook) LastExchange() []string {
	return l.lastQSOLocked().MyExchange
}

// QTCs

func (l *Logbook) AddQTCSeries(series model.QTCSeries) {
	addedQTCs, score, err := l.addQTCSeriesLocked(series)
	if err != nil {
		// this must never happen, otherwise we have made a mistake
		panic(err)
	}

	for _, qtc := range addedQTCs {
		l.emitQTCAdded(qtc)
	}
	l.emitScoreChanged(score)
}

func (l *Logbook) addQTCSeriesLocked(series model.QTCSeries) ([]model.QTC, model.Score, error) {
	l.dataLock.Lock()
	defer l.dataLock.Unlock()

	addedQTCs := make([]model.QTC, 0, len(series.QTCs))
	for _, qtc := range series.QTCs {
		qtc.TheirCallsign = series.TheirCallsign
		qtc.Header = series.Header
		err := l.addQTC(qtc, true)
		if err != nil {
			return nil, model.Score{}, err
		}

		addedQTCs = append(addedQTCs, qtc)
	}
	l.scoreCounter.AddQTCSeries(series)
	score := l.scoreCounter.Score()

	return addedQTCs, score, nil
}

func (l *Logbook) addQTC(qtc model.QTC, write bool) error {
	if err := qtc.VerifyComplete(); err != nil {
		return fmt.Errorf("Logbook.addQTC: cannot log QTC %v: %w", qtc, err)
	}

	if write {
		err := l.writer.WriteQTC(qtc)
		if err != nil {
			return err
		}
	}

	theirCallsign := qtc.TheirCallsign.String()
	if qtc.Kind == model.SentQTC {
		if existing, ok := l.sentQTCs[qtc.QSONumber]; ok {
			return fmt.Errorf("Logbook.addQTC: QTC for QSO #%d already exists, cannot log another QTC for the same QSO: %v", qtc.QSONumber, existing)
		}
		l.sentQTCs[qtc.QSONumber] = qtc
		err := l.registerQTCSeries(qtc)
		if err != nil {
			return err
		}
		l.removeAvailableQTC(qtc)

		count := l.qtcsSentTo[theirCallsign]
		count++
		l.qtcsSentTo[theirCallsign] = count
	} else {
		l.receivedQTCs = append(l.receivedQTCs, qtc)
		err := l.registerQTCSeries(qtc)
		if err != nil {
			return err
		}
		count := l.qtcsReceivedFrom[theirCallsign]
		count++
		l.qtcsReceivedFrom[theirCallsign] = count
	}

	return nil
}

func (l *Logbook) registerQTCSeries(qtc model.QTC) error {
	switch qtc.Kind {
	case model.SentQTC:
		index := qtc.Header.SeriesNumber - 1
		switch {
		case index < 0: // this must never happen
			return fmt.Errorf("Logbook.registerQTCSeries: invalid QTC series number %d, must be greater than 0", qtc.Header.SeriesNumber)
		case len(l.sentQTCSeries) == index: // the first of a new series
			series := model.QTCSeries{
				TheirCallsign: qtc.TheirCallsign,
				Header:        qtc.Header,
				QTCs:          []model.QTC{qtc},
			}
			l.sentQTCSeries = append(l.sentQTCSeries, series)
		case len(l.sentQTCSeries) > index: // the next of an existing series
			series := l.sentQTCSeries[index]
			series.QTCs = append(series.QTCs, qtc)
			l.sentQTCSeries[index] = series
			// TODO: check if the series contains more than Header.QTCCount
		default: // this must never happen, the calculation of the next series number is broken
			return fmt.Errorf("Logbook.registerQTCSeries: unknown QTC series number %d, should not be greater than %d", qtc.Header.SeriesNumber, len(l.sentQTCSeries))
		}
		return nil
	case model.ReceivedQTC:
		key := qtc.SeriesKey()
		series, ok := l.receivedQTCSeries[key]
		if !ok {
			series = model.QTCSeries{
				TheirCallsign: qtc.TheirCallsign,
				Header:        qtc.Header,
				QTCs:          []model.QTC{},
			}
		}
		series.QTCs = append(series.QTCs, qtc)
		l.receivedQTCSeries[key] = series
		return nil
	default:
		return nil
	}
}

func (l *Logbook) addAvailableQTCForQSO(qso model.QSO) {
	qtc := sentQTCFromQSO(qso)
	for i, availableQTC := range l.availableQTCs {
		if availableQTC.QSONumber == qso.MyNumber {
			l.availableQTCs[i] = qtc
			return
		}
	}
	l.availableQTCs = append(l.availableQTCs, qtc)
}

func (l *Logbook) removeAvailableQTC(qtc model.QTC) {
	if qtc.Kind != model.SentQTC {
		return
	}
	index := -1
	for i := range l.availableQTCs {
		if qtc.QSONumber == l.availableQTCs[i].QSONumber {
			index = i
			break
		}
	}
	switch {
	case index < 0:
	case index < len(l.availableQTCs)-1:
		l.availableQTCs = append(l.availableQTCs[:index], l.availableQTCs[index+1:]...)
	case index == len(l.availableQTCs)-1:
		l.availableQTCs = l.availableQTCs[:index]
	}
}

func sentQTCFromQSO(qso model.QSO) model.QTC {
	return model.QTC{
		Kind:        model.SentQTC,
		QSONumber:   qso.MyNumber,
		QTCTime:     model.QTCTimeFromTimestamp(qso.Time),
		QTCCallsign: qso.Callsign,
		QTCNumber:   qso.TheirNumber,
	}
}

func (l *Logbook) AllQTCs() []model.QTC {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	return l.allQTCs()
}

func (l *Logbook) allQTCs() []model.QTC {
	result := make([]model.QTC, 0, len(l.sentQTCs)+len(l.receivedQTCs))
	for _, qtc := range l.sentQTCs {
		result = append(result, qtc)
	}
	result = append(result, l.receivedQTCs...)
	slices.SortStableFunc(result, model.QTCByTimestamp)
	return result
}

func (l *Logbook) QTCsInLog(theirCall model.Callsign) (sent, received int) {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	if !l.qtcsEnabled {
		return 0, 0
	}

	theirCallStr := theirCall.String()
	sent = l.qtcsSentTo[theirCallStr]
	received = l.qtcsReceivedFrom[theirCallStr]

	return sent, received
}

func (l *Logbook) AvailableFor(theirCall model.Callsign) int {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	if !l.qtcsEnabled {
		return 0
	}

	theirCallStr := theirCall.String()
	theirQTCCount := l.qtcsSentTo[theirCallStr]
	theirQSOCount := 0
	for _, qtc := range l.availableQTCs {
		if qtc.QTCCallsign.String() == theirCallStr {
			theirQSOCount++
		}
	}
	return min(model.MaxQTCsPerCall-theirQTCCount, len(l.availableQTCs)-theirQSOCount)
}

func (l *Logbook) PrepareFor(theirCall model.Callsign, count int) []model.QTC {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	if !l.qtcsEnabled {
		return nil
	}

	theirCallStr := theirCall.String()
	theirQTCCount := l.qtcsSentTo[theirCallStr]
	maxLen := max(0, min(model.MaxQTCsPerCall-theirQTCCount, count))

	result := make([]model.QTC, 0, maxLen)
	for _, qtc := range l.availableQTCs {
		if len(result) >= maxLen {
			break
		}
		if qtc.QTCCallsign.String() != theirCallStr {
			qtc.TheirCallsign = theirCall
			result = append(result, qtc)
		}
	}

	return result
}

func (l *Logbook) NextSeriesNumber() int {
	return len(l.sentQTCSeries) + 1
}

// Derived Data

func (l *Logbook) Score() model.Score {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	return l.scoreCounter.Score()
}

func (l *Logbook) Total() int {
	return l.Score().Result().Result()
}

func (l *Logbook) refreshDerivedData() model.Score {
	l.scoreCounter.Clear()
	l.dupes = make(dupeIndex)
	l.worked = make(dupeIndex)
	l.callsigns = scp.NewDatabase()

	for i, qso := range l.qsos {
		qso = l.scoreCounter.AddQSO(qso)
		l.qsos[i] = qso
		l.addDerivedDataForQSO(qso)
	}

	for _, series := range l.sentQTCSeries {
		l.scoreCounter.AddQTCSeries(series)
	}
	for _, series := range l.receivedQTCSeries {
		l.scoreCounter.AddQTCSeries(series)
	}

	return l.scoreCounter.Score()
}

func (l *Logbook) addDerivedDataForQSO(qso model.QSO) {
	dupeBand, dupeMode := l.dupeBandAndMode(qso.Band, qso.Mode)
	l.dupes.Add(qso.Callsign, dupeBand, dupeMode, qso.MyNumber)
	l.worked.Add(qso.Callsign, model.NoBand, model.NoMode, qso.MyNumber)
	l.callsigns.Add(qso.Callsign.String())
}

func (l *Logbook) dupeBandAndMode(band model.Band, mode model.Mode) (model.Band, model.Mode) {
	switch l.bandRule {
	case conval.Once:
		return model.NoBand, model.NoMode
	case conval.OncePerBand:
		return band, model.NoMode
	case conval.OncePerBandAndMode:
		return band, mode
	default:
		return model.NoBand, model.NoMode
	}
}

func (l *Logbook) FindDuplicateQSOs(callsign model.Callsign, band model.Band, mode model.Mode) []model.QSO {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	band, mode = l.dupeBandAndMode(band, mode)
	numbers := l.dupes.Get(callsign, band, mode)

	return l.getQSOs(numbers)
}

func (l *Logbook) FindWorkedQSOs(callsign model.Callsign, band model.Band, mode model.Mode) ([]model.QSO, bool) {
	qsos := l.findWorkedQSOsLocked(callsign)
	if len(qsos) == 0 {
		return qsos, false
	}

	duplicate := false
	for _, qso := range qsos {
		switch l.bandRule {
		case conval.Once:
			duplicate = true
		case conval.OncePerBand:
			duplicate = (qso.Band == band)
		case conval.OncePerBandAndMode:
			duplicate = (qso.Band == band) && (qso.Mode == mode)
		default:
			duplicate = false
		}
		if duplicate {
			break
		}
	}
	return qsos, duplicate
}

func (l *Logbook) findWorkedQSOsLocked(callsign model.Callsign) []model.QSO {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	numbers := l.worked.Get(callsign, model.NoBand, model.NoMode)
	return l.getQSOs(numbers)
}

func (l *Logbook) getQSOs(numbers []model.QSONumber) []model.QSO {
	result := make([]model.QSO, 0, len(numbers))
	for _, n := range numbers {
		listIndex, found := l.findQSOIndex(n)
		if !found {
			log.Printf("QSO number %d not found", n)
			continue
		}
		qso := l.qsos[listIndex]
		if len(result) > 0 && n > result[len(result)-1].MyNumber {
			result = append(result, qso)
		} else {
			resultIndex, found := findIndex(result, n)
			if !found {
				result = append(result[:resultIndex+1], result[resultIndex:]...)
			}
			result[resultIndex] = qso
		}
	}
	return result
}

func findIndex(list []model.QSO, number model.QSONumber) (int, bool) {
	low := 0
	high := len(list) - 1

	for low <= high {
		median := (low + high) / 2

		if list[median].MyNumber < number {
			low = median + 1
		} else {
			high = median - 1
		}
	}

	if low == len(list) || list[low].MyNumber != number {
		return low, false
	}

	return low, true
}

func (l *Logbook) Find(s string) ([]model.AnnotatedCallsign, error) {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	if l.callsigns == nil {
		return nil, nil
	}
	matches, err := l.callsigns.Find(s)
	if err != nil {
		return nil, err
	}

	return toAnnotatedCallsigns(matches, l.callsignParser), nil
}

func toAnnotatedCallsigns(matches []scp.Match, parser model.CallsignParser) []model.AnnotatedCallsign {
	result := make([]model.AnnotatedCallsign, 0, len(matches))

	for _, match := range matches {
		annotatedCallsign, err := toAnnotatedCallsign(match, parser)
		if err != nil {
			log.Print(err)
			continue
		}
		result = append(result, annotatedCallsign)
	}

	return result
}

func toAnnotatedCallsign(match scp.Match, parser model.CallsignParser) (model.AnnotatedCallsign, error) {
	cs, err := parser.Parse(match.Key())
	if err != nil {
		return model.AnnotatedCallsign{}, err
	}
	return model.AnnotatedCallsign{
		Callsign:   cs,
		Assembly:   toMatchingAssembly(match),
		Comparable: match,
		Compare: func(a any, b any) bool {
			aMatch, aOk := a.(scp.Match)
			bMatch, bOk := b.(scp.Match)
			if !aOk || !bOk {
				return false
			}
			return aMatch.LessThan(bMatch)
		},
	}, nil
}

func toMatchingAssembly(match scp.Match) model.MatchingAssembly {
	result := make(model.MatchingAssembly, len(match.Assembly))

	for i, part := range match.Assembly {
		result[i] = model.MatchingPart{OP: model.MatchingOperation(part.OP), Value: part.Value}
	}

	return result
}

func (l *Logbook) FillSummary(summary *model.Summary) {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	l.scoreCounter.FillSummary(summary)
}

func (l *Logbook) Value(callsign model.Callsign, entity dxcc.Prefix, band model.Band, mode model.Mode, exchange []string) (points, multis int, multiValues map[conval.Property]string) {
	l.dataLock.RLock()
	defer l.dataLock.RUnlock()

	return l.scoreCounter.Value(callsign, entity, band, mode, exchange)
}

// Notifications

func (l *Logbook) Notify(listener any) {
	l.listeners = append(l.listeners, listener)
}

func (l *Logbook) emitNotificationsAfterRefresh(qsos []model.QSO, qtcs []model.QTC, score model.Score) {
	l.emitLogbookCleared()
	for _, qso := range qsos {
		l.emitQSOAdded(qso)
	}
	for _, qtc := range qtcs {
		l.emitQTCAdded(qtc)
	}
	l.emitScoreChanged(score)
}

func (l *Logbook) emitLogbookCleared() {
	for _, rawListener := range l.listeners {
		if listener, ok := rawListener.(LogbookClearedListener); ok {
			listener.LogbookCleared()
		}
	}
}

func (l *Logbook) emitLogbookLoaded() {
	for _, rawListener := range l.listeners {
		if listener, ok := rawListener.(LogbookLoadedListener); ok {
			listener.LogbookLoaded()
		}
	}
}

func (l *Logbook) emitQSOAdded(qso model.QSO) {
	for _, rawListener := range l.listeners {
		if listener, ok := rawListener.(QSOAddedListener); ok {
			listener.QSOAdded(qso)
		}
	}
}

func (l *Logbook) emitQTCAdded(qtc model.QTC) {
	for _, rawListener := range l.listeners {
		if listener, ok := rawListener.(QTCAddedListener); ok {
			listener.QTCAdded(qtc)
		}
	}
}

func (l *Logbook) emitScoreChanged(score model.Score) {
	for _, rawListener := range l.listeners {
		if listener, ok := rawListener.(ScoreChangedListener); ok {
			listener.ScoreChanged(score)
		}
	}
}
