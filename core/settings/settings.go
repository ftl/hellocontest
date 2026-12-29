package settings

import (
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ftl/conval"
	"github.com/ftl/hamradio/locator"
	"github.com/ftl/hamradio/scp"

	"github.com/ftl/hellocontest/core/callhistory"
	"github.com/ftl/hellocontest/core/dxcc"
	"github.com/ftl/hellocontest/core/model"
)

const contestStartTimeFormat = "02-01-2006 15:04"
const callHistoryArchiveURL = "https://n1mmwp.hamdocs.com/mmfiles/categories/callhistory"

type StationListener interface {
	StationChanged(model.Station)
}

type StationListenerFunc func(model.Station)

func (f StationListenerFunc) StationChanged(station model.Station) {
	f(station)
}

type ContestListener interface {
	ContestChanged(model.Contest)
}

type ContestListenerFunc func(model.Contest)

func (f ContestListenerFunc) ContestChanged(contest model.Contest) {
	f(contest)
}

type ContestPagesListener interface {
	ContestPagesChanged(rulesAvailable bool, uploadAvailable bool)
}

type ContestPagesListenerFunc func(bool, bool)

func (f ContestPagesListenerFunc) ContestPagesChanged(rulesAvailable bool, uploadAvailable bool) {
	f(rulesAvailable, uploadAvailable)
}

type SettingsListener interface {
	SettingsChanged(model.Settings)
}

type SettingsListenerFunc func(model.Settings)

func (f SettingsListenerFunc) SettingsChanged(settings model.Settings) {
	f(settings)
}

type Writer interface {
	WriteStation(model.Station) error
	WriteContest(model.Contest) error
}

type ConfigurationFileOpener func()

type BrowserOpener func(string)

type DXCCEntities interface {
	Find(string) (dxcc.Prefix, bool)
}

type CallHistory interface {
	Activate(filename string)
	Deactivate()
	SelectFieldNames(fieldNames []string)
}

type XchangeRegexpMatcher func(*regexp.Regexp, string) (string, bool)

type View interface {
	Show()
	ShowMessage(string)
	HideMessage()
	Ready() bool

	SetStationCallsign(string)
	SetStationOperator(string)
	SetStationLocator(string)
	SetStationBandplanOptions(ids []string, labels []string)
	SetStationBandplan(id string)

	SetContestIdentifiers(ids []string, texts []string)
	SelectContestIdentifier(string)

	SetContestExchangeFields([]model.ExchangeField)
	SetContestExchangeValue(index int, value string)
	SetContestGenerateSerialExchange(active bool, sensitive bool)
	SetContestGenerateReport(active bool, sensitive bool)
	SetContestEnableQTCs(bool)
	SetContestDetailedMultis(value bool, enabled bool)

	SetContestName(string)
	SetContestStartTime(string)
	SetOperationModeSprint(bool)
	SetContestCallHistoryFile(string)
	SetContestCallHistoryFieldName(i int, value string)
	SetContestAvailableCallHistoryFieldNames([]string)

	SetQSOsGoal(string)
	SetPointsGoal(string)
	SetMultisGoal(string)
}

func New(configurationFileOpener ConfigurationFileOpener, clock model.Clock, browserOpener BrowserOpener, callHistory CallHistory, station model.Station, contest model.Contest, callsignParser model.CallsignParser) *Settings {
	result := &Settings{
		writer:                  new(nullWriter),
		clock:                   clock,
		view:                    new(nullView),
		configurationFileOpener: configurationFileOpener,
		browserOpener:           browserOpener,
		callHistory:             callHistory,
		station:                 station,
		contest:                 contest,
		defaultStation:          station,
		defaultContest:          contest,
		savedStation:            station,
		savedContest:            deepCopyContest(contest),
		callsignParser:          callsignParser,
	}

	if callHistory == nil {
		result.callHistory = new(nullCallHistory)
	}

	result.availableCallHistoryFieldNames = make([]string, 0, len(scp.DefaultFieldSet))
	for _, fieldName := range scp.DefaultFieldSet {
		result.availableCallHistoryFieldNames = append(result.availableCallHistoryFieldNames, string(fieldName))
	}

	return result
}

type Settings struct {
	callsignParser                 model.CallsignParser
	writer                         Writer
	clock                          model.Clock
	view                           View
	configurationFileOpener        ConfigurationFileOpener
	browserOpener                  BrowserOpener
	callHistory                    CallHistory
	entities                       DXCCEntities
	reportFieldIndex               int
	serialExchangeFieldIndex       int
	availableCallHistoryFieldNames []string

	listeners []any

	station model.Station
	contest model.Contest

	defaultStation model.Station
	defaultContest model.Contest

	savedStation model.Station
	savedContest model.Contest
}

func (s *Settings) SetDXCCEntities(entities DXCCEntities) {
	s.entities = entities
}

func (s *Settings) multiProperties() []conval.Property {
	// the rules of the contest decide per station which properties count, for example the
	// WAG counts the entities for a german station and the districts for all others
	if s.entities == nil {
		return nil
	}
	entity, found := s.entities.Find(s.station.Callsign.String())
	if !found {
		return nil
	}
	return s.contest.MultiProperties(model.ContestSetup(s.station, entity))
}

func (s *Settings) SetWriter(writer Writer) {
	if writer == nil {
		s.writer = new(nullWriter)
		return
	}
	s.writer = writer
}

func (s *Settings) SetView(view View) {
	if view == nil {
		panic("settings.Settings.SetView must not be called with nil")
	}
	if _, ok := s.view.(*nullView); !ok {
		panic("settings.Settings.SetView was already called")
	}

	s.view = view
	s.showSettings()
}

func (s *Settings) SetAvailableCallHistoryFieldNames(fieldNames []string) {
	s.availableCallHistoryFieldNames = fieldNames

	s.updateExchangeFields()
}

func (s *Settings) Notify(listener any) {
	s.listeners = append(s.listeners, listener)

	s.updateContestPages()
}

func (s *Settings) Station() model.Station {
	return s.station
}

func (s *Settings) SetStation(station model.Station) {
	s.station = station
	s.savedStation = station
	s.emitStationChanged()
}

func (s *Settings) StationDirty() bool {
	return s.savedStation != s.station
}

func (s *Settings) emitStationChanged() {
	for _, listener := range s.listeners {
		if stationListener, ok := listener.(StationListener); ok {
			stationListener.StationChanged(s.station)
		}
	}
}

func (s *Settings) Contest() model.Contest {
	return s.contest
}

func (s *Settings) SetContest(contest model.Contest) {
	s.contest = contest
	s.savedContest = deepCopyContest(contest)
	s.contest.UpdateExchangeFields()
	s.callHistory.Activate(s.contest.CallHistoryFilename)
	s.callHistory.SelectFieldNames(s.contest.CallHistoryFieldNames)
	s.emitContestChanged()
}

func deepCopyContest(contest model.Contest) model.Contest {
	result := contest

	result.ExchangeValues = make([]string, len(contest.ExchangeValues))
	copy(result.ExchangeValues, contest.ExchangeValues)

	result.CallHistoryFieldNames = make([]string, len(contest.CallHistoryFieldNames))
	copy(result.CallHistoryFieldNames, contest.CallHistoryFieldNames)

	return result
}

func (s *Settings) ContestDirty() bool {
	return fmt.Sprintf("%v", s.savedContest) != fmt.Sprintf("%v", s.contest)
}

func (s *Settings) emitContestChanged() {
	for _, listener := range s.listeners {
		if contestListener, ok := listener.(ContestListener); ok {
			contestListener.ContestChanged(s.contest)
		}
	}
}

func (s *Settings) emitContestPagesChanged(rulesAvailable bool, uploadAvailable bool) {
	for _, listener := range s.listeners {
		if contestPagesListener, ok := listener.(ContestPagesListener); ok {
			contestPagesListener.ContestPagesChanged(rulesAvailable, uploadAvailable)
		}
	}
}

func (s *Settings) emitSettingsChanged() {
	for _, listener := range s.listeners {
		if SettingsListener, ok := listener.(SettingsListener); ok {
			SettingsListener.SettingsChanged(s)
		}
	}
}

func (s *Settings) Show() {
	s.showSettings()
	s.view.Show()
	s.view.HideMessage()
}

func (s *Settings) showSettings() {
	if !s.view.Ready() {
		return
	}

	// station
	s.view.SetStationCallsign(s.station.Callsign.String())
	s.view.SetStationOperator(s.station.Operator.String())
	s.view.SetStationLocator(s.station.Locator.String())
	s.view.SetStationBandplanOptions(bandplanOptions())
	bandplanID := s.station.Bandplan
	if bandplanID == "" {
		bandplanID = model.DefaultBandplanID
	}
	s.view.SetStationBandplan(bandplanID.String())

	// contest definition
	s.view.SetContestIdentifiers(s.ContestIdentifiers())

	if s.contest.Definition != nil {
		s.view.SelectContestIdentifier(strings.ToUpper(string(s.contest.Definition.Identifier)))
	} else {
		s.view.SelectContestIdentifier("")
	}

	s.updateContestPages()
	s.updateExchangeFields()

	s.view.SetContestName(s.contest.Name)
	s.view.SetContestStartTime(s.formattedContestStartTime())
	s.view.SetOperationModeSprint(s.contest.OperationModeSprint)
	s.view.SetContestEnableQTCs(s.contest.EnableQTCs)
	s.showDetailedMultis()
	s.view.SetContestCallHistoryFile(s.contest.CallHistoryFilename)
	s.view.SetQSOsGoal(strconv.Itoa(s.contest.QSOsGoal))
	s.view.SetPointsGoal(strconv.Itoa(s.contest.PointsGoal))
	s.view.SetMultisGoal(strconv.Itoa(s.contest.MultisGoal))
}

func (s *Settings) RefreshView() {
	s.showSettings()
}

func (s *Settings) formattedContestStartTime() string {
	if s.contest.StartTime.IsZero() {
		return ""
	}
	return s.contest.StartTime.Format(contestStartTimeFormat)
}

func (s *Settings) Save() {
	modified := false
	if s.StationDirty() {
		modified = true
		s.emitStationChanged()
		s.savedStation = s.station
		s.writer.WriteStation(s.savedStation)
	}
	if s.ContestDirty() {
		modified = true
		s.contest.UpdateExchangeFields()
		s.emitContestChanged()
		s.savedContest = deepCopyContest(s.contest)
		s.writer.WriteContest(s.savedContest)
	}
	if modified {
		s.emitSettingsChanged()
	}
}

func (s *Settings) Reset() {
	s.station = s.defaultStation
	s.contest = deepCopyContest(s.defaultContest)
	s.contest.StartTime = time.Time{}
	s.contest.UpdateExchangeFields()
	// the call history of the old contest must not survive into the new contest
	s.callHistory.Activate(s.contest.CallHistoryFilename)
	s.callHistory.SelectFieldNames(s.contest.CallHistoryFieldNames)

	log.Printf("GOALS: q %d p %d m %d", s.contest.QSOsGoal, s.contest.PointsGoal, s.contest.MultisGoal)

	s.showSettings()
	s.emitStationChanged()
	s.emitContestChanged()
}

func (s *Settings) OpenConfigurationFile() {
	if s.configurationFileOpener == nil {
		return
	}
	s.configurationFileOpener()
}

func (s *Settings) EnterStationCallsign(value string) {
	cs, err := s.callsignParser.Parse(value)
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%v", err))
		return
	}
	s.view.HideMessage()
	s.station.Callsign = cs
}

func (s *Settings) EnterStationOperator(value string) {
	var cs model.Callsign
	var err error
	if value != "" {
		cs, err = s.callsignParser.Parse(value)
	}
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%v", err))
		return
	}
	s.view.HideMessage()
	s.station.Operator = cs
}

func (s *Settings) EnterStationLocator(value string) {
	var loc locator.Locator
	var err error
	if value != "" {
		loc, err = locator.Parse(value)
	}
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%v", err))
		return
	}
	s.view.HideMessage()
	s.station.Locator = loc
}

func (s *Settings) EnterStationBandplan(id string) {
	s.station.Bandplan = model.BandplanID(id)
}

// bandplanOptions returns the selectable bandplan identifiers and labels as
// plain strings for the view.
func bandplanOptions() (ids []string, labels []string) {
	bandplanIDs, labels := model.BandplanIDs()
	ids = make([]string, len(bandplanIDs))
	for i, id := range bandplanIDs {
		ids[i] = id.String()
	}
	return ids, labels
}

func (s *Settings) SelectContestIdentifier(contestIdentifier string) {
	s.contest.Definition = s.ContestDefinition(contestIdentifier)
	s.updateContestPages()
	s.updateExchangeFields()

	if s.contest.Definition != nil {
		s.contest.Name = s.ProposeContestName(string(s.contest.Definition.Identifier))
		s.contest.EnableQTCs = s.contest.Definition.Scoring.HasQTCs()
		s.view.SetContestName(s.contest.Name)
		s.view.SetContestEnableQTCs(s.contest.EnableQTCs)
	}
}

func (s *Settings) ContestIdentifiers() ([]string, []string) {
	definitionNames, err := conval.IncludedDefinitionNames()
	if err != nil {
		log.Printf("Cannot get the included contest definitions: %v", err)
		return nil, nil
	}

	// TODO: add support for user provided definitions here, e.g. by putting conval files into .local/share/hamradio/

	ids := make([]string, 1, len(definitionNames)+1)
	ids[0] = ""
	ids = append(ids, definitionNames...)
	texts := make([]string, len(ids))
	for i, id := range ids {
		definition, err := conval.IncludedDefinition(id)
		if err != nil {
			continue
		}
		ids[i] = strings.ToUpper(id)
		texts[i] = fmt.Sprintf("%s - %s", strings.ToUpper(id), definition.Name)
	}

	return ids, texts
}

func (s *Settings) ContestDefinition(contestIdentifier string) *conval.Definition {
	if contestIdentifier == "" {
		return nil
	}

	result, err := conval.IncludedDefinition(contestIdentifier)
	if err != nil {
		log.Printf("Cannot find the selected contest definition %s: %v", contestIdentifier, err)
		return nil
	}

	return result
}

func (s *Settings) ProposeContestName(contestIdentifier string) string {
	year := s.clock.Now().Format("2006")
	return fmt.Sprintf("%s %s", contestIdentifier, year)
}

func (s *Settings) updateContestPages() {
	if s.contest.Definition == nil {
		s.emitContestPagesChanged(false, false)
	} else {
		s.emitContestPagesChanged(s.contest.Definition.OfficialRules != "", s.contest.Definition.UploadURL != "")
	}
}

func (s *Settings) updateExchangeFields() {
	if !s.view.Ready() {
		return
	}

	s.view.SetContestAvailableCallHistoryFieldNames(s.availableCallHistoryFieldNames)

	var exchangeFields []model.ExchangeField
	if s.contest.Definition == nil {
		exchangeFields = nil
	} else {
		exchangeFields = model.DefinitionsToExchangeFields(s.contest.Definition.ExchangeFields(), model.MyExchangeField)
	}
	s.view.SetContestExchangeFields(exchangeFields)

	newLen := len(exchangeFields)
	s.contest.ExchangeValues = ensureLen(s.contest.ExchangeValues, newLen)
	s.contest.CallHistoryFieldNames = ensureLen(s.contest.CallHistoryFieldNames, newLen)

	exclusiveSerialField := false
	s.serialExchangeFieldIndex = -1
	s.reportFieldIndex = -1
	for i, value := range s.contest.ExchangeValues {
		field := exchangeFields[i]
		if field.CanContainSerial {
			s.serialExchangeFieldIndex = i
		}
		if field.CanContainReport {
			s.reportFieldIndex = i
		}
		if len(field.Properties) == 1 && field.CanContainSerial {
			value = ""
			s.contest.ExchangeValues[i] = value
			s.contest.GenerateSerialExchange = true
			exclusiveSerialField = true
		}
		if len(field.Properties) == 1 && field.CanContainReport {
			value = ""
			s.contest.ExchangeValues[i] = value
			s.contest.GenerateReport = true
		}
		s.contest.ExchangeValues[i] = value
		s.view.SetContestExchangeValue(i+1, value)
	}

	s.view.SetContestGenerateSerialExchange(s.contest.GenerateSerialExchange, !exclusiveSerialField)
	s.view.SetContestGenerateReport(s.contest.GenerateReport, true)

	for i, value := range s.contest.CallHistoryFieldNames {
		if value != "" {
			s.view.SetContestCallHistoryFieldName(i, value)
			continue
		}

		field := exchangeFields[i]
		var fieldName string
		switch {
		case field.Properties.Contains(conval.RSTProperty) || field.Properties.Contains(conval.SerialNumberProperty):
			fieldName = ""
		case len(field.Properties) == 1 && field.Properties.Contains(conval.NameProperty):
			fieldName = callhistory.NameField
		default:
			fieldName = callhistory.Exch1Field
		}
		s.contest.CallHistoryFieldNames[i] = fieldName
		s.view.SetContestCallHistoryFieldName(i, fieldName)
	}
}

func ensureLen(a []string, l int) []string {
	if len(a) < l {
		return append(a, make([]string, l-len(a))...)
	}
	if len(a) > l {
		return a[:l]
	}
	return a
}

func (s *Settings) OpenContestRulesPage() {
	if s.contest.Definition == nil {
		return
	}
	url := s.contest.Definition.OfficialRules
	if url == "" {
		return
	}
	s.browserOpener(url)
}

func (s *Settings) OpenContestUploadPage() {
	if s.contest.Definition == nil {
		return
	}
	url := s.contest.Definition.UploadURL
	if url == "" {
		return
	}
	s.browserOpener(url)
}

func (s *Settings) OpenCallHistoryArchivePage() {
	s.browserOpener(callHistoryArchiveURL)
}

func (s *Settings) ClearCallHistory() {
	s.contest.CallHistoryFilename = ""
	clear(s.contest.CallHistoryFieldNames)
	s.callHistory.Deactivate()

	s.view.SetContestCallHistoryFile(s.contest.CallHistoryFilename)
	for i := range s.contest.CallHistoryFieldNames {
		s.view.SetContestCallHistoryFieldName(i, s.contest.CallHistoryFieldNames[i])
	}
}

func (s *Settings) EnterContestExchangeValue(field model.EntryField, value string) {
	i := field.ExchangeIndex() - 1
	if i < 0 {
		s.view.ShowMessage(fmt.Sprintf("%s is not an exchange field!", field))
		return
	}
	if i >= len(s.contest.ExchangeValues) {
		s.view.ShowMessage(fmt.Sprintf("%s is outside the exchange field array (%d)", field, len(s.contest.ExchangeValues)))
		return
	}
	s.view.HideMessage()
	s.contest.ExchangeValues[i] = value
}

func (s *Settings) EnterContestGenerateSerialExchange(value bool) {
	s.contest.GenerateSerialExchange = value
	if s.serialExchangeFieldIndex >= 0 {
		s.view.SetContestExchangeValue(s.serialExchangeFieldIndex+1, "")
	}
}

func (s *Settings) EnterContestGenerateReport(value bool) {
	s.contest.GenerateReport = value
	if s.reportFieldIndex < 0 {
		return
	}

	report := ""
	if !value && s.contest.Definition != nil {
		contestModes := s.contest.Definition.Modes
		if len(contestModes) == 1 {
			report = defaultReportForMode(contestModes[0])
		}
	}
	s.view.SetContestExchangeValue(s.reportFieldIndex+1, report)
}

func defaultReportForMode(mode conval.Mode) string {
	switch mode {
	case conval.ModeCW, conval.ModeRTTY, conval.ModeDigital:
		return "599"
	case conval.ModeSSB, conval.ModeFM:
		return "59"
	default:
		return ""
	}
}

func (s *Settings) EnterContestName(value string) {
	s.contest.Name = value
}

func (s *Settings) EnterContestStartTime(value string) {
	if value == "" {
		s.contest.StartTime = time.Time{}
		return
	}

	startTime, err := time.Parse(contestStartTimeFormat, value)
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%s is not a valid start time, use the format dd-mm-yyyy hh:mm.", value))
		return
	}
	s.view.HideMessage()

	s.contest.StartTime = startTime
}

func (s *Settings) SetContestStartTimeToday() {
	year, month, day := s.clock.Now().Date()
	s.contest.StartTime = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	s.view.HideMessage()
	s.view.SetContestStartTime(s.formattedContestStartTime())
}

func (s *Settings) SetContestStartTimeNow() {
	s.contest.StartTime = s.clock.Now().UTC().Truncate(time.Hour)
	s.view.HideMessage()
	s.view.SetContestStartTime(s.formattedContestStartTime())
}

func (s *Settings) SetOperationModeSprint(value bool) {
	s.contest.OperationModeSprint = value
}

func (s *Settings) SetContestEnableQTCs(value bool) {
	s.contest.EnableQTCs = value
}

func (s *Settings) showDetailedMultis() {
	// with only one property there is nothing to show in detail, the operator cannot
	// select the option and the contest loses the stored value
	properties := s.multiProperties()
	enabled := len(properties) > 1
	s.contest.DetailedMultis = s.contest.DetailedMultis && enabled
	s.view.SetContestDetailedMultis(s.contest.DetailedMultis, enabled)
}

func (s *Settings) SetContestDetailedMultis(value bool) {
	s.contest.DetailedMultis = value
}

func (s *Settings) EnterContestCallHistoryFile(value string) {
	s.contest.CallHistoryFilename = value
	s.callHistory.Activate(s.contest.CallHistoryFilename)
	s.callHistory.SelectFieldNames(s.contest.CallHistoryFieldNames)
	s.view.SetContestCallHistoryFile(value)
}

func (s *Settings) EnterContestCallHistoryFieldName(field model.EntryField, value string) {
	i := field.ExchangeIndex() - 1
	if i < 0 || i >= len(s.contest.CallHistoryFieldNames) {
		log.Printf("call history field name is out of range: %d", i)
		return
	}

	s.contest.CallHistoryFieldNames[i] = value
	s.callHistory.SelectFieldNames(s.contest.CallHistoryFieldNames)
}

func (s *Settings) EnterQSOsGoal(value string) {
	intValue, err := strconv.Atoi(value)
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%v", err))
		return
	}
	if intValue < 0 {
		intValue = 0
	}

	s.view.HideMessage()
	s.contest.QSOsGoal = intValue
}

func (s *Settings) EnterPointsGoal(value string) {
	intValue, err := strconv.Atoi(value)
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%v", err))
		return
	}
	if intValue < 0 {
		intValue = 0
	}

	s.view.HideMessage()
	s.contest.PointsGoal = intValue
}

func (s *Settings) EnterMultisGoal(value string) {
	intValue, err := strconv.Atoi(value)
	if err != nil {
		s.view.ShowMessage(fmt.Sprintf("%v", err))
		return
	}
	if intValue < 0 {
		intValue = 0
	}

	s.view.HideMessage()
	s.contest.MultisGoal = intValue
}

type nullCallHistory struct{}

func (h *nullCallHistory) Activate(string)           {}
func (h *nullCallHistory) Deactivate()               {}
func (h *nullCallHistory) SelectFieldNames([]string) {}

type nullWriter struct{}

func (w *nullWriter) WriteStation(model.Station) error { return nil }
func (w *nullWriter) WriteContest(model.Contest) error { return nil }

var _ View = new(nullView)

type nullView struct{}

func (v *nullView) Show()                                              {}
func (v *nullView) ShowMessage(string)                                 {}
func (v *nullView) HideMessage()                                       {}
func (v *nullView) Ready() bool                                        { return false }
func (v *nullView) SetStationCallsign(string)                          {}
func (v *nullView) SetStationOperator(string)                          {}
func (v *nullView) SetStationLocator(string)                           {}
func (v *nullView) SetStationBandplanOptions(ids, labels []string)     {}
func (v *nullView) SetStationBandplan(string)                          {}
func (v *nullView) SetContestIdentifiers(ids []string, texts []string) {}
func (v *nullView) SetContestPagesAvailable(bool, bool)                {}
func (v *nullView) SelectContestIdentifier(string)                     {}
func (v *nullView) SetContestExchangeFields([]model.ExchangeField)     {}
func (v *nullView) SetContestExchangeValue(index int, value string)    {}
func (v *nullView) SetContestGenerateSerialExchange(bool, bool)        {}
func (v *nullView) SetContestGenerateReport(bool, bool)                {}
func (v *nullView) SetContestEnableQTCs(bool)                          {}
func (v *nullView) SetContestDetailedMultis(bool, bool)                {}
func (v *nullView) SetContestName(string)                              {}
func (v *nullView) SetContestStartTime(string)                         {}
func (v *nullView) SetOperationModeSprint(bool)                        {}
func (v *nullView) SetContestCallHistoryFile(string)                   {}
func (v *nullView) SetContestCallHistoryFieldName(int, string)         {}
func (v *nullView) SetContestAvailableCallHistoryFieldNames([]string)  {}
func (v *nullView) SetQSOsGoal(string)                                 {}
func (v *nullView) SetPointsGoal(string)                               {}
func (v *nullView) SetMultisGoal(string)                               {}
