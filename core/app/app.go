package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ftl/hamradio/bandplan"

	"github.com/ftl/hellocontest/core/actions"
	"github.com/ftl/hellocontest/core/bandmap"
	"github.com/ftl/hellocontest/core/callhistory"
	"github.com/ftl/hellocontest/core/callinfo"
	"github.com/ftl/hellocontest/core/cfg"
	"github.com/ftl/hellocontest/core/clock"
	"github.com/ftl/hellocontest/core/cluster"
	"github.com/ftl/hellocontest/core/dxcc"
	"github.com/ftl/hellocontest/core/entry"
	"github.com/ftl/hellocontest/core/export/adif"
	"github.com/ftl/hellocontest/core/export/cabrillo"
	"github.com/ftl/hellocontest/core/export/csv"
	"github.com/ftl/hellocontest/core/export/summary"
	"github.com/ftl/hellocontest/core/hamdial"
	"github.com/ftl/hellocontest/core/hamdxmap"
	"github.com/ftl/hellocontest/core/keyer"
	"github.com/ftl/hellocontest/core/logbook"
	"github.com/ftl/hellocontest/core/model"
	"github.com/ftl/hellocontest/core/newcontest"
	"github.com/ftl/hellocontest/core/parrot"
	"github.com/ftl/hellocontest/core/qtc"
	"github.com/ftl/hellocontest/core/radio"
	"github.com/ftl/hellocontest/core/rate"
	"github.com/ftl/hellocontest/core/remote"
	"github.com/ftl/hellocontest/core/score"
	"github.com/ftl/hellocontest/core/scp"
	"github.com/ftl/hellocontest/core/session"
	"github.com/ftl/hellocontest/core/settings"
	"github.com/ftl/hellocontest/core/store"
	"github.com/ftl/hellocontest/core/vfo"
	"github.com/ftl/hellocontest/core/workmode"
)

// NewController returns a new instance of the AppController interface.
func NewController(version string, clock model.Clock, quitter Quitter, asyncRunner model.AsyncRunner, configuration Configuration, sponsors string) *Controller {
	return &Controller{
		version:       version,
		clock:         clock,
		quitter:       quitter,
		asyncRunner:   asyncRunner,
		configuration: configuration,
		sponsors:      sponsors,
	}
}

type Controller struct {
	view View

	filename string
	// a script brings its own log file, which must not become the session's last file
	scriptedFilename string
	// a script works with the demo radio, so that the state of the radio does not depend
	// on the transceiver that was connected the last time
	demoRadio          bool
	demoRadioSingleVFO bool

	version       string
	clock         model.Clock
	session       *session.Session
	configuration Configuration
	sponsors      string
	quitter       Quitter
	asyncRunner   model.AsyncRunner
	store         *store.FileStore

	bandplan          bandplan.Bandplan
	dxccFinder        *dxcc.Finder
	callsignParser    model.CallsignParser
	scpFinder         *scp.Finder
	callHistoryFinder *callhistory.Finder
	hamDXMap          *hamdxmap.HamDXMap
	focusedVFO        model.VFOID

	VFOs                     []*vfo.VFO
	Logbook                  *logbook.Logbook
	QSOList                  *logbook.QSOList
	QTCList                  *logbook.QTCList
	Entry                    *entry.Controller
	ClockView                *clock.Controller
	ScoreController          *score.Controller
	Workmode                 *workmode.Controller
	Radio                    *radio.Controller
	Keyer                    *keyer.Keyer
	Callinfo                 *callinfo.Callinfo
	Rate                     *rate.Counter
	ServiceStatus            *ServiceStatus
	NewContestController     *newcontest.Controller
	SummaryController        *summary.Controller
	ExportCabrilloController *cabrillo.Controller
	QTCController            *qtc.Controller
	Settings                 *settings.Settings
	Bandmap                  *bandmap.Bandmap
	BandMatrix               *bandmap.BandMatrix
	Clusters                 *cluster.Clusters
	Parrot                   *parrot.Parrot
	Dial                     *hamdial.Controller

	remoteServer *remote.Server
}

// View defines the visual functionality of the main application window.
type View interface {
	BringToFront()
	ShowFilename(string)
	SelectOpenFile(title string, dir string, patterns ...string) (string, bool, error)
	SelectSaveFile(title string, dir string, filename string, patterns ...string) (string, bool, error)
	ShowInfoDialog(string, ...any)
	ShowQuestionDialog(string, ...any) bool
	ShowErrorDialog(string, ...any)
}

// Configuration provides read access to the configuration data.
type Configuration interface {
	LogDirectory() string
	HamDXMapPort() int
	Station(model.CallsignParser) model.Station
	Contest() model.Contest
	KeyerSettings() model.KeyerSettings
	KeyerPresets() []model.KeyerPreset
	SpotLifetime() time.Duration
	SpotSources() []model.SpotSource
	Radios() []model.Radio
	Keyers() []model.Keyer
	RemoteServerSettings() model.RemoteServerSettings
}

// Script can be used to automate things
type Script interface {
	Step(ctx context.Context, app *Controller, ui func(func())) bool
}

// Quitter allows to quit the application. This interface is used to call the actual application framework to quit.
type Quitter interface {
	Quit()
}

const (
	wikiURL     = "https://github.com/ftl/hellocontest/wiki"
	sponsorsURL = "https://github.com/sponsors/ftl"
)

func (c *Controller) SetView(view View) {
	c.view = view
	c.view.ShowFilename(c.filename)
}

func (c *Controller) Startup() {
	c.session = session.NewDefaultSession()
	err := c.session.Restore()
	if err != nil {
		log.Printf("Cannot restore session: %v", err)
		c.session = session.NewDefaultSession()
	}

	c.ServiceStatus = newServiceStatus(c.asyncRunner)

	c.dxccFinder = dxcc.New()
	c.callsignParser = c.dxccFinder.Parser()

	c.callHistoryFinder = callhistory.New(c.ServiceStatus.StatusChanged, c.callsignParser)
	c.Settings = settings.New(
		c.OpenConfigurationFile,
		c.clock,
		c.openWithExternalApplication,
		c.callHistoryFinder,
		c.configuration.Station(c.callsignParser),
		c.configuration.Contest(),
		c.callsignParser,
	)
	c.callHistoryFinder.Notify(c.Settings)
	c.NewContestController = newcontest.NewController(c.Settings, c.configuration.LogDirectory())
	c.ExportCabrilloController = cabrillo.NewController()

	c.bandplan = model.BandplanByID(c.configuration.Station(c.callsignParser).Bandplan)
	// the settings need the DXCC entity of the station to find the multiplier properties
	c.Settings.SetDXCCEntities(c.dxccFinder)
	c.scpFinder = scp.New(c.callsignParser)
	c.hamDXMap = hamdxmap.NewHamDXMap(c.configuration.HamDXMapPort())

	c.QSOList = logbook.NewQSOList(c.Settings)
	c.QTCList = logbook.NewQTCList()
	c.ScoreController = score.NewController(c.Settings)

	c.Logbook = logbook.NewLogbook(c.clock, c.Settings, c.dxccFinder, c.callsignParser)
	c.Logbook.Notify(c.QSOList)
	c.Logbook.Notify(c.QTCList)
	c.Logbook.Notify(c.ScoreController)

	c.Bandmap = bandmap.NewBandmap(c.clock, c.Settings, c.Logbook, c.session, c.asyncRunner, bandmap.DefaultUpdatePeriod, c.configuration.SpotLifetime())
	c.Logbook.Notify(c.Bandmap)

	c.Clusters = cluster.NewClusters(c.configuration.SpotSources(), c.Bandmap, c.bandplan, c.dxccFinder, c.clock, c.configuration.SpotLifetime(), c.asyncRunner, c.callsignParser)
	c.Entry = entry.NewController(
		c.Settings,
		c.clock,
		c.Logbook,
		c.QSOList,
		c.Bandmap,
		c.asyncRunner,
		c.callsignParser,
	)
	c.Entry.SetESMEnabled(c.session.ESM())
	c.Entry.Notify(c.session)
	c.Entry.Notify(c.hamDXMap)
	c.Bandmap.Notify(c.Entry)
	c.Logbook.Notify(c.Entry)
	c.QSOList.Notify(c.Entry)

	c.ClockView = clock.NewController(c.clock, c.asyncRunner)

	c.SummaryController = summary.NewController(c.Logbook)

	c.Workmode = workmode.NewController()
	c.Workmode.Notify(c.Entry)
	c.Entry.Notify(c.Workmode)
	c.QSOList.Notify(c.Workmode)

	c.Callinfo = callinfo.New(c.dxccFinder, c.scpFinder, c.callHistoryFinder, c.Logbook, c.Logbook, c.Logbook, c.callsignParser)
	c.Entry.SetCallinfo(c.Callinfo)
	c.Callinfo.Notify(c.Entry)

	radios := c.configuration.Radios()
	if c.demoRadio {
		radios = append(radios, model.DemoRadio(c.demoRadioSingleVFO))
	}
	c.Radio = radio.NewController(radios, c.configuration.Keyers(), c.bandplan, c.asyncRunner)
	c.Radio.Notify(c.ServiceStatus)
	// the entry controller gets the VFO events from the VFOs, not from the raw stream of
	// the radio, because only the VFO knows whether the application commanded a change.
	// Therefore it only gets the radio level events here.
	c.Radio.Notify(model.RadioChangedListenerFunc(c.Entry.RadioChanged))
	c.Radio.Notify(model.CurrentVFOListenerFunc(c.Entry.CurrentVFOChanged))
	c.Radio.Notify(model.TXVFOListenerFunc(c.Entry.TXVFOChanged))
	c.Radio.Notify(c.Callinfo)
	c.Radio.Notify(c.Workmode)
	c.Entry.SetVFOSwitcher(c.Radio)
	c.Bandmap.Notify(c.Radio) // TODO implement Entry... in radio.Controller

	c.VFOs = make([]*vfo.VFO, model.VFOCount)
	for vfoID := range len(c.VFOs) {
		v := vfo.NewVFO(model.VFOID(vfoID), fmt.Sprintf("VFO %d", vfoID+1), c.clock, c.bandplan, c.Logbook, c.asyncRunner)
		v.SetClient(c.Radio)
		c.VFOs[vfoID] = v
		c.Entry.SetVFO(model.VFOID(vfoID), v)
		v.Notify(c.Entry)
		c.Logbook.Notify(v)
		c.Workmode.Notify(v)
	}
	c.Bandmap.SetVFO(c.VFOs[model.VFO1])
	c.Entry.Notify(model.FocusedVFOListenerFunc(func(vfo model.VFOID) {
		c.focusedVFO = vfo
	}))

	c.Entry.Notify(c.Bandmap)
	c.Radio.Notify(c.Bandmap)
	c.Bandmap.Notify(bandmap.CQMarkerSelectedListenerFunc(c.gotoCQMarker))
	c.Bandmap.Notify(bandmap.MarkerSelectedListenerFunc(func(model.VFOID, model.BandmapMarker) {
		if c.view != nil {
			c.view.BringToFront()
		}
	}))
	c.Bandmap.Notify(bandmap.EntrySelectedListenerFunc(func(model.VFOID, model.BandmapEntry) {
		// the spot list may live in its own window, therefore the main window with the
		// entry fields comes to the front
		if c.view != nil {
			c.view.BringToFront()
		}
	}))
	for _, v := range c.VFOs {
		v.Notify(c.Bandmap)
	}

	c.BandMatrix = bandmap.NewBandMatrix(&vfoBandSwitcher{vfos: c.VFOs}, c.Entry, c.asyncRunner)
	c.Bandmap.Notify(c.BandMatrix)
	c.Radio.Notify(c.BandMatrix)
	c.Entry.Notify(c.BandMatrix)
	for _, v := range c.VFOs {
		v.Notify(c.BandMatrix)
	}

	c.Radio.SetSendSpotsToTci(c.session.SendSpotsToTci())
	if c.demoRadio {
		// not through c.SelectRadio: the selection must not survive in the session
		if err := c.Radio.SelectRadio(model.DemoRadioName); err != nil {
			log.Printf("Cannot select the demo radio: %v", err)
		}
	} else {
		c.Radio.SelectRadio(c.session.Radio1())
		c.Radio.SelectKeyer(c.session.Keyer1())
	}

	c.Keyer = keyer.New(c.Settings, c.Radio, c.configuration.KeyerSettings(), c.Workmode.Workmode(), c.configuration.KeyerPresets())
	c.Keyer.SetVFOSwitcher(c.Radio)
	c.Keyer.SetValues(c.Entry.CurrentValues)
	c.Keyer.Notify(c.ServiceStatus)
	c.Keyer.Notify(c.Entry)
	c.Keyer.Notify(c.Bandmap)
	c.Entry.Notify(c.Keyer)
	c.Workmode.Notify(c.Keyer)
	c.Entry.SetKeyer(c.Keyer)

	remoteSettings := c.configuration.RemoteServerSettings()
	if remoteSettings.Enabled {
		c.remoteServer = remote.NewServer(c, c.Keyer, remoteSettings.Port, c.asyncRunner)
		if err := c.remoteServer.Start(); err != nil {
			log.Printf("remote server failed to start: %v", err)
			c.remoteServer = nil
			c.ServiceStatus.StatusChanged(model.RemoteService, false)
		} else {
			c.ServiceStatus.StatusChanged(model.RemoteService, true)
		}
	} else {
		c.ServiceStatus.StatusChanged(model.RemoteService, false)
	}

	c.QTCController = qtc.NewController(c.clock, c, c.Logbook, c.QTCList, c.Entry, c.Keyer, c.callsignParser)

	c.Rate = rate.NewCounter(c.clock, c.asyncRunner)
	c.QSOList.Notify(logbook.QSOsClearedListenerFunc(c.Rate.Clear))
	c.QSOList.Notify(logbook.QSOAddedListenerFunc(c.Rate.Add))

	c.Bandmap.SetCallinfo(c.Callinfo)
	c.Bandmap.Notify(c.Callinfo)
	c.Logbook.Notify(c.Callinfo)

	c.Parrot = parrot.New(c.Workmode, c.Keyer, c.asyncRunner)
	c.Keyer.SetParrot(c.Parrot)
	c.Keyer.Notify(c.Parrot)
	c.Workmode.Notify(c.Parrot)
	c.Entry.Notify(c.Parrot)
	c.Parrot.Notify(c.Entry)

	c.Dial = hamdial.New(c, c.asyncRunner)

	c.Settings.Notify(c.Entry)
	c.Settings.Notify(c.Workmode)
	c.Settings.Notify(c.Keyer)
	c.Settings.Notify(c.Logbook)
	c.Settings.Notify(c.QSOList)
	c.Settings.Notify(c.QTCController)
	c.Settings.Notify(c.ScoreController)
	c.Settings.Notify(c.Rate)
	c.Settings.Notify(c.Callinfo)
	c.Settings.Notify(c.Clusters)
	c.Settings.Notify(c.Bandmap)
	c.Settings.Notify(c.dxccFinder)
	c.Settings.Notify(c.callHistoryFinder)
	c.Settings.Notify(settings.SettingsListenerFunc(func(s model.Settings) {
		if !c.dxccFinder.Available() {
			return
		}
		if !c.Logbook.Valid() {
			c.Logbook.Refresh()
		}
	}))
	c.Settings.Notify(settings.StationListenerFunc(func(station model.Station) {
		bp := model.BandplanByID(station.Bandplan)
		for _, v := range c.VFOs {
			v.SetBandplan(bp)
		}
		c.Radio.SetBandplan(bp)
		c.Clusters.SetBandplan(bp)
		c.Refresh()
	}))

	c.dxccFinder.WhenAvailable(func() {
		c.asyncRunner(func() {
			// TODO: check this
			if !c.Logbook.Valid() {
				c.Logbook.StationChanged(c.Settings.Station())
				c.Logbook.ContestChanged(c.Settings.Contest())
			}
			if !c.QSOList.Valid() {
				c.QSOList.ContestChanged(c.Settings.Contest())
			}
			if !c.Clusters.Valid() {
				c.Clusters.StationChanged(c.Settings.Station())
			}
			c.Refresh()
		})
		c.ServiceStatus.StatusChanged(model.DXCCService, true)
	})
	c.scpFinder.WhenAvailable(func() {
		c.ServiceStatus.StatusChanged(model.SCPService, true)
	})
	c.ServiceStatus.StatusChanged(model.MapService, true)
	c.hamDXMap.WhenStopped(func() {
		c.ServiceStatus.StatusChanged(model.MapService, false)
	})

	// Toggle the workmode to make sure all the listeners are notified about the current workmode.
	c.Workmode.SetWorkmode(model.Run)
	c.Workmode.SetWorkmode(model.SearchPounce)

	c.ClockView.StartAutoRefresh()
	c.Rate.StartAutoRefresh()

	err = c.openCurrentLog()
	if err != nil {
		c.Quit()
	}
}

func (c *Controller) SetScriptedFilename(filename string) {
	c.scriptedFilename = filename
}

func (c *Controller) UseDemoRadio(singleVFO bool) {
	c.demoRadio = true
	c.demoRadioSingleVFO = singleVFO
}

func (c *Controller) openCurrentLog() error {
	filename := c.session.LastFilename()
	if c.scriptedFilename != "" {
		filename = c.scriptedFilename
	}
	store := store.NewFileStore(filename, c.callsignParser)
	if !store.Exists() {
		err := store.Clear()
		if err != nil {
			log.Printf("Cannot create %s: %v", filepath.Base(filename), err)
			return err
		}
		err = store.WriteStation(c.Settings.Station())
		if err != nil {
			log.Printf("Cannot write station settings to %s: %v", filepath.Base(filename), err)
			return err
		}
		err = store.WriteContest(c.Settings.Contest())
		if err != nil {
			log.Printf("Cannot write contest settings to %s: %v", filepath.Base(filename), err)
			return err
		}
		err = store.WriteKeyer(c.Keyer.KeyerSettings())
		if err != nil {
			log.Printf("Cannot write contest settings to %s: %v", filepath.Base(filename), err)
			return err
		}
	}

	qsos, station, contest, keyerSettings, qtcs, err := store.ReadAll()
	if err != nil {
		log.Printf("Cannot load %s: %v", filepath.Base(filename), err)
		qsos = []model.QSO{}
		qtcs = []model.QTC{}
	} else {
		c.Settings.SetWriter(store)
		if station != nil {
			c.Settings.SetStation(*station)
		}
		if contest != nil {
			c.Settings.SetContest(*contest)
		}
		c.Keyer.SetWriter(store)
		if keyerSettings != nil {
			c.Keyer.SetSettings(*keyerSettings, "")
		}
	}
	c.loadLogbook(filename, store, qsos, qtcs)
	return nil
}

func (c *Controller) loadLogbook(filename string, store *store.FileStore, qsos []model.QSO, qtcs []model.QTC) {
	c.filename = filename
	c.store = store
	c.Logbook.Load(store, qsos, qtcs)

	if c.view != nil {
		c.view.ShowFilename(c.filename)
	}

	if c.filename != c.scriptedFilename {
		err := c.session.SetLastFilename(c.filename)
		if err != nil {
			log.Println(err)
		}
	}
}

func (c *Controller) Shutdown() {
	if c.remoteServer != nil {
		c.remoteServer.Stop()
	}
	c.Radio.Stop()
}

func (c *Controller) RunScript(ctx context.Context, script Script) {
	go func() {
		cont := true
		for cont {
			select {
			case <-ctx.Done():
				return
			default:
				cont = script.Step(ctx, c, c.asyncRunner)
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
}

func (c *Controller) OpenWiki() {
	c.openWithExternalApplication(wikiURL)
}

func (c *Controller) About() {
	var sponsorText string

	sponsors := strings.Split(c.sponsors, "\n")
	if len(sponsors) > 0 {
		for sponsors[len(sponsors)-1] == "" {
			sponsors = sponsors[:len(sponsors)-1]
		}
		sponsorsCSV := strings.Join(sponsors, ", ")
		sponsorText = fmt.Sprintf("sponsored by:\n%s\n\n", sponsorsCSV)
	}

	c.view.ShowInfoDialog("Hello Contest\n\nVersion %s\n\n%sThis software is published under the MIT License.\n(c) Florian Thienel/DL3NEY", c.version, sponsorText)
}

func (c *Controller) ShowInfo(format string, args ...any) {
	c.view.ShowInfoDialog(format, args...)
}

func (c *Controller) ShowQuestion(format string, args ...any) bool {
	return c.view.ShowQuestionDialog(format, args...)
}

func (c *Controller) ShowError(format string, args ...any) {
	c.view.ShowErrorDialog(format, args...)
}

func (c *Controller) Sponsors() {
	c.openWithExternalApplication(sponsorsURL)
}

func (c *Controller) OpenContestRulesPage() {
	c.Settings.OpenContestRulesPage()
}

func (c *Controller) OpenContestUploadPage() {
	c.Settings.OpenContestUploadPage()
}

func (c *Controller) OpenSettings() {
	c.Settings.Show()
}

func (c *Controller) OpenConfigurationFile() {
	c.openWithExternalApplication(cfg.AbsoluteFilename())
}

func (c *Controller) openWithExternalApplication(filename string) {
	cmd := exec.Command("xdg-open", filename)
	err := cmd.Run()
	if err != nil {
		c.view.ShowErrorDialog("Cannot open the file %s with its external application: %v", filename, err)
	}
}

func (c *Controller) Quit() {
	c.quitter.Quit()
}

func (c *Controller) proposeFilename() string {
	return proposeFilename(c.Settings.Contest().Name, c.Settings.Station().Callsign.BaseCall)
}

func proposeFilename(contestName, callsign string) string {
	result := strings.Join([]string{contestName, callsign}, " ")
	result = strings.TrimSpace(result)
	result = strings.ToUpper(result)
	result = strings.ReplaceAll(result, " ", "_")
	return result
}

func (c *Controller) New() {
	var err error
	newContest, ok := c.NewContestController.Run()
	if !ok {
		return
	}

	var proposedName string
	if newContest.Name == "" {
		proposedName = c.Settings.ProposeContestName(newContest.Identifier)
	} else {
		proposedName = newContest.Name
	}
	proposedFilename := proposeFilename(proposedName, c.Settings.Station().Callsign.BaseCall) + ".log"

	filename, ok, err := c.view.SelectSaveFile("New Logfile", c.configuration.LogDirectory(), proposedFilename, "*.log")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	store := store.NewFileStore(filename, c.callsignParser)
	err = store.Clear()
	if err != nil {
		c.view.ShowErrorDialog("Cannot create %s: %v", filepath.Base(newContest.Filename), err)
		return
	}

	c.Settings.Reset()
	c.Settings.SelectContestIdentifier(newContest.Identifier)
	c.Settings.EnterContestName(newContest.Name)
	c.Keyer.SetSettings(c.configuration.KeyerSettings(), newContest.Identifier)

	err = store.WriteStation(c.Settings.Station())
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(newContest.Filename), err)
		return
	}
	err = store.WriteContest(c.Settings.Contest())
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(newContest.Filename), err)
		return
	}
	err = store.WriteKeyer(c.Keyer.KeyerSettings())
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(newContest.Filename), err)
		return
	}

	c.Settings.SetWriter(store)
	c.Keyer.SetWriter(store)
	c.loadLogbook(filename, store, nil, nil)

	c.OpenSettings()
}

func (c *Controller) Open() {
	filename, ok, err := c.view.SelectOpenFile("Open Logfile", c.configuration.LogDirectory(), "*.log")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	store := store.NewFileStore(filename, c.callsignParser)
	qsos, station, contest, keyerSettings, qtcs, err := store.ReadAll()
	if err != nil {
		c.view.ShowErrorDialog("Cannot open %s: %v", filepath.Base(filename), err)
		return
	}

	c.Settings.SetWriter(store)
	if station != nil {
		c.Settings.SetStation(*station)
	}
	if contest != nil {
		c.Settings.SetContest(*contest)
	}
	c.Keyer.SetWriter(store)
	if keyerSettings != nil {
		c.Keyer.SetSettings(*keyerSettings, "")
	}
	c.loadLogbook(filename, store, qsos, qtcs)
}

func (c *Controller) SaveAs() {
	proposedName := c.proposeFilename() + ".log"
	filename, ok, err := c.view.SelectSaveFile("Save Logfile As", c.configuration.LogDirectory(), proposedName, "*.log")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	store := store.NewFileStore(filename, c.callsignParser)
	err = store.Clear()
	if err != nil {
		c.view.ShowErrorDialog("Cannot create %s: %v", filepath.Base(filename), err)
		return
	}
	err = store.WriteStation(c.Settings.Station())
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(filename), err)
		return
	}
	err = store.WriteContest(c.Settings.Contest())
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(filename), err)
		return
	}
	err = store.WriteKeyer(c.Keyer.KeyerSettings())
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(filename), err)
		return
	}

	err = c.Logbook.WriteAll(store)
	if err != nil {
		c.view.ShowErrorDialog("Cannot save as %s: %v", filepath.Base(filename), err)
		return
	}

	c.filename = filename
	c.store = store
	c.Settings.SetWriter(store)
	c.Logbook.SetWriter(store)
	c.view.ShowFilename(c.filename)

	err = c.session.SetLastFilename(c.filename)
	if err != nil {
		log.Println(err)
	}
}

func (c *Controller) ExportSummary() {
	result, ok := c.SummaryController.Run(c.Settings)
	if !ok {
		return
	}

	proposedName := c.proposeFilename() + "_summary.txt"
	filename, ok, err := c.view.SelectSaveFile("Export Summary File", c.configuration.LogDirectory(), proposedName, "*.txt")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		c.view.ShowErrorDialog("Cannot open file %s: %v", filename, err)
		return
	}
	defer file.Close()

	err = summary.Export(file, result.Summary)
	if err != nil {
		c.view.ShowErrorDialog("Cannot export summary to %s: %v", filename, err)
		return
	}

	if result.OpenAfterExport {
		c.openWithExternalApplication(filename)
	}
}

func (c *Controller) ExportCabrillo() {
	result, ok := c.ExportCabrilloController.Run(c.Settings, c.Logbook.Total(), c.Logbook.AllQSOs(), c.Logbook.AllQTCs())
	if !ok {
		return
	}

	proposedName := c.proposeFilename() + ".cabrillo"
	filename, ok, err := c.view.SelectSaveFile("Export Cabrillo File", c.configuration.LogDirectory(), proposedName, "*.cabrillo")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		c.view.ShowErrorDialog("Cannot open file %s: %v", filename, err)
		return
	}
	defer file.Close()

	err = cabrillo.Export(file, result.Export)
	if err != nil {
		c.view.ShowErrorDialog("Cannot export Cabrillo to %s: %v", filename, err)
		return
	}

	if result.OpenUploadAfterExport {
		c.OpenContestUploadPage()
	}
	if result.OpenAfterExport {
		c.openWithExternalApplication(filename)
	}
}

func (c *Controller) ExportADIF() {
	proposedName := c.proposeFilename() + ".adif"
	filename, ok, err := c.view.SelectSaveFile("Export ADIF File", c.configuration.LogDirectory(), proposedName, "*.adif")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		c.view.ShowErrorDialog("Cannot open file %s: %v", filename, err)
		return
	}
	defer file.Close()
	err = adif.Export(file, c.Logbook.AllQSOs()...)
	if err != nil {
		c.view.ShowErrorDialog("Cannot export ADIF to %s: %v", filename, err)
		return
	}
}

func (c *Controller) ExportCSV() {
	proposedName := c.proposeFilename() + ".csv"
	filename, ok, err := c.view.SelectSaveFile("Export CSV File", c.configuration.LogDirectory(), proposedName, "*.csv")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
		return
	}

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		c.view.ShowErrorDialog("Cannot open file %s: %v", filename, err)
		return
	}
	defer file.Close()
	err = csv.Export(
		file,
		c.Settings.Station().Callsign,
		c.Logbook.AllQSOs()...)
	if err != nil {
		c.view.ShowErrorDialog("Cannot export Cabrillo to %s: %v", filename, err)
		return
	}
}

func (c *Controller) ExportCallhistory() {
	proposedName := c.proposeFilename() + ".txt"
	filename, ok, err := c.view.SelectSaveFile("Export Call History File", c.configuration.LogDirectory(), proposedName, "*.txt")
	if !ok {
		return
	}
	if err != nil {
		c.view.ShowErrorDialog("Cannot select a file: %v", err)
	}

	file, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		c.view.ShowErrorDialog("Cannot open file %s: %v", filename, err)
	}
	defer file.Close()

	err = callhistory.Export(file, c.Settings.Contest().CallHistoryFieldNames, c.Logbook.AllQSOs()...)
	if err != nil {
		c.view.ShowErrorDialog("Cannot export call history to %s: %v", filename, err)
		return
	}
	c.openWithExternalApplication(filename)
}

func (c *Controller) ShowQSOs() {
	c.QSOList.Show()
	c.view.BringToFront()
}

func (c *Controller) ShowQTCs() {
	c.QTCList.Show()
	c.view.BringToFront()
}

func (c *Controller) ShowScoreGraph() {
	c.ScoreController.ShowGraph()
	c.view.BringToFront()
}

func (c *Controller) ShowScoreTable() {
	c.ScoreController.ShowTable()
	c.view.BringToFront()
}

func (c *Controller) ShowRate() {
	c.Rate.Show()
	c.view.BringToFront()
}

func (c *Controller) ShowSpots() {
	c.view.BringToFront()
	c.Bandmap.Show()
}

func (c *Controller) ShowBandMatrix() {
	// the band matrix may live in the window of the spot list, therefore it comes to the
	// front after the main window
	c.view.BringToFront()
	c.BandMatrix.Show()
}

func (c *Controller) ShowClock() {
	c.ClockView.Show()
	c.view.BringToFront()
}

func (c *Controller) Refresh() {
	c.Logbook.Refresh()
}

func (c *Controller) ClearEntryFields() {
	c.Entry.Clear()
}

func (c *Controller) GotoEntryFields() {
	// the entry fields may sit behind another window of the application
	if c.view != nil {
		c.view.BringToFront()
	}
	c.Entry.Activate()
}

func (c *Controller) EditLastQSO() {
	c.Entry.EditLastQSO()
}

func (c *Controller) RefreshPrediction() {
	c.Entry.RefreshPrediction()
}

func (c *Controller) LogQSO() {
	c.Entry.Log()
}

func (c *Controller) StartParrot() {
	c.Parrot.Start()
}

func (c *Controller) ESMEnabled() bool {
	return c.Entry.ESMEnabled()
}

func (c *Controller) SetESMEnabled(enabled bool) {
	c.Entry.SetESMEnabled(enabled)
}

func (c *Controller) SwitchToSPWorkmode() {
	c.Workmode.SetWorkmode(model.SearchPounce)
}

func (c *Controller) SwitchToRunWorkmode() {
	c.Workmode.SetWorkmode(model.Run)
}

func (c *Controller) OfferQTC() {
	c.QTCController.OfferQTC()
}

func (c *Controller) RequestQTC() {
	c.QTCController.RequestQTC()
}

func (c *Controller) SetHamDialActive(active bool) {
	err := c.Dial.SetActive(active)
	if err != nil {
		c.ShowError("%v", err)
	}
}

func (c *Controller) ActivateBestMatchOnFrequency() {
	c.SwitchToSPWorkmode()
	c.Entry.SelectBestMatchOnFrequency()
	c.Entry.NextESMStep()
}

func (c *Controller) NextESMStep() {
	c.Entry.NextESMStep()
}

func (c *Controller) FocusVFO1() {
	c.Entry.FocusVFO1()
}

func (c *Controller) FocusVFO2() {
	c.Entry.FocusVFO2()
}

func (c *Controller) IncrementalTuningActive(vfo model.VFOID, kind model.IncrementalTuningKind) bool {
	return c.VFOs[vfo].IncrementalTuningActive(kind)
}

func (c *Controller) FocusedIncrementalTuningActive(kind model.IncrementalTuningKind) bool {
	return c.IncrementalTuningActive(c.focusedVFO, kind)
}

func (c *Controller) SetIncrementalTuningActive(vfo model.VFOID, kind model.IncrementalTuningKind, active bool) {
	c.VFOs[vfo].SetIncrementalTuningActive(kind, active)
}

func (c *Controller) SetFocusedIncrementalTuningActive(kind model.IncrementalTuningKind, active bool) {
	c.SetIncrementalTuningActive(c.focusedVFO, kind, active)
}

func (c *Controller) ShiftIncrementalTuning(vfo model.VFOID, kind model.IncrementalTuningKind, delta model.Frequency) {
	c.VFOs[vfo].ShiftIncrementalTuning(kind, delta)
}

func (c *Controller) ShiftFocusedIncrementalTuning(kind model.IncrementalTuningKind, delta model.Frequency) {
	c.ShiftIncrementalTuning(c.focusedVFO, kind, delta)
}

func (c *Controller) XITUp() {
	c.ShiftFocusedIncrementalTuning(model.XIT, vfo.DefaultXITShift)
}

func (c *Controller) XITDown() {
	c.ShiftFocusedIncrementalTuning(model.XIT, -vfo.DefaultXITShift)
}

func (c *Controller) RITUp() {
	c.ShiftFocusedIncrementalTuning(model.RIT, vfo.DefaultRITShift)
}

func (c *Controller) RITDown() {
	c.ShiftFocusedIncrementalTuning(model.RIT, -vfo.DefaultRITShift)
}

func (c *Controller) ToggleIncrementalTuning() {
	c.VFOs[c.focusedVFO].ToggleAvailableIncrementalTuning()
}

func (c *Controller) IncrementalTuningUp() {
	c.VFOs[c.focusedVFO].ShiftAvailableIncrementalTuning(1)
}

func (c *Controller) IncrementalTuningDown() {
	c.VFOs[c.focusedVFO].ShiftAvailableIncrementalTuning(-1)
}

func (c *Controller) ShiftFrequency(delta model.Frequency) {
	c.Entry.ShiftFrequency(delta)
}

func (c *Controller) FrequencyUp() {
	c.ShiftFrequency(vfo.DefaultFrequencyShift)
}

func (c *Controller) FrequencyDown() {
	c.ShiftFrequency(-vfo.DefaultFrequencyShift)
}

func (c *Controller) KeyerShiftSpeed(delta int) {
	c.Keyer.ShiftSpeed(delta)
}

func (c *Controller) KeyerSpeedUp() {
	c.KeyerShiftSpeed(keyer.DefaultSpeedShift)
}

func (c *Controller) KeyerSpeedDown() {
	c.KeyerShiftSpeed(-keyer.DefaultSpeedShift)
}

func (c *Controller) MarkInBandmap() {
	c.Entry.MarkInBandmap()
}

func (c *Controller) MarkWithNumberInBandmap(number int) {
	c.Entry.MarkWithNumberInBandmap(number)
}

func (c *Controller) DeleteMarker() {
	c.Bandmap.DeleteMarkerOnFrequency()
}

func (c *Controller) IgnoreSpot() {
	c.Bandmap.IgnoreEntryOnFrequency()
}

func (c *Controller) RestoreSpot() {
	c.Bandmap.RestoreEntryOnFrequency()
}

func (c *Controller) GotoHighestValueSpot() {
	c.Bandmap.GotoHighestValueEntry()
}

func (c *Controller) GotoNearestSpot() {
	// the rig reports a frequency change with a delay, therefore the active VFO knows the
	// current frequency better than the bandmap
	c.Bandmap.GotoNearestEntry(c.VFOs[c.focusedVFO].Frequency())
}

func (c *Controller) GotoCQFrequency() {
	c.Bandmap.GotoCQMarker()
}

func (c *Controller) GotoNumberedMarker(number int) {
	c.Bandmap.GotoNumberedMarker(number)
}

func (c *Controller) gotoCQMarker(marker model.BandmapMarker) {
	// only VFO1 works in the running workmode, therefore the CQ frequency always belongs
	// to VFO1, no matter which VFO is focused
	c.Entry.SetFocusedVFO(model.VFO1)
	c.Workmode.SetWorkmode(model.Run)
	c.Entry.MarkerSelected(model.VFO1, marker)
	if c.view != nil {
		c.view.BringToFront()
	}
}

func (c *Controller) GotoNextSpotUp() {
	c.Bandmap.GotoNextEntryUp()
}

func (c *Controller) GotoNextSpotDown() {
	c.Bandmap.GotoNextEntryDown()
}

func (c *Controller) SendSpotsToTci() bool {
	return c.session.SendSpotsToTci()
}

func (c *Controller) SetSendSpotsToTci(sendSpotsToTci bool) {
	if c.Radio == nil {
		return
	}
	c.Radio.SetSendSpotsToTci(sendSpotsToTci)

	err := c.session.SetSendSpotsToTci(sendSpotsToTci)
	if err != nil {
		log.Println(err)
	}
}

func (c *Controller) SetSpotSourceEnabled(name string, enabled bool) {
	c.Clusters.SetSpotSourceEnabled(name, enabled)
}

func (c *Controller) SelectRadio(name string) {
	err := c.Radio.SelectRadio(name)
	if err != nil {
		return
	}

	err = c.session.SetRadio1(c.Radio.Radio())
	if err != nil {
		log.Println(err)
	}
	err = c.session.SetKeyer1(c.Radio.Keyer())
	if err != nil {
		log.Println(err)
	}
}

func (c *Controller) SelectKeyer(name string) {
	err := c.Radio.SelectKeyer(name)
	if err != nil {
		log.Println(err) // TODO show an error dialog
		return
	}

	err = c.session.SetKeyer1(c.Radio.Keyer())
	if err != nil {
		log.Println(err)
	}
}

func (c *Controller) Stop() {
	c.Keyer.Stop()
}

func (c *Controller) DoubleStop() {
	c.Entry.Clear()
}

// shiftAmount reads the "amount" parameter and parses it into an int. It
// returns def if the parameter is missing or empty, and an error if it is
// present but cannot be parsed.
func shiftAmount(params map[string]string, def int) (int, error) {
	s, ok := params["amount"]
	if !ok || s == "" {
		return def, nil
	}
	return strconv.Atoi(s)
}

func markerNumber(params map[string]string) (int, error) {
	s, ok := params["number"]
	if !ok || s == "" {
		return 0, fmt.Errorf("missing number parameter")
	}
	number, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	if number < 1 {
		return 0, fmt.Errorf("invalid marker number: %d", number)
	}
	return number, nil
}

func (c *Controller) DoAction(id string, params map[string]string) error {
	switch id {
	case actions.RadioShiftFrequency:
		amount, err := shiftAmount(params, int(vfo.DefaultFrequencyShift))
		if err != nil {
			return err
		}
		c.ShiftFrequency(model.Frequency(amount))
	case actions.RadioFrequencyUp:
		c.FrequencyUp()
	case actions.RadioFrequencyDown:
		c.FrequencyDown()
	case actions.RadioShiftXIT:
		amount, err := shiftAmount(params, int(vfo.DefaultXITShift))
		if err != nil {
			return err
		}
		c.ShiftFocusedIncrementalTuning(model.XIT, model.Frequency(amount))
	case actions.RadioXITUp:
		c.XITUp()
	case actions.RadioXITDown:
		c.XITDown()
	case actions.RadioShiftRIT:
		amount, err := shiftAmount(params, int(vfo.DefaultRITShift))
		if err != nil {
			return err
		}
		c.ShiftFocusedIncrementalTuning(model.RIT, model.Frequency(amount))
	case actions.RadioRITUp:
		c.RITUp()
	case actions.RadioRITDown:
		c.RITDown()
	case actions.IncrementalTuningToggle:
		c.ToggleIncrementalTuning()
	case actions.IncrementalTuningUp:
		c.IncrementalTuningUp()
	case actions.IncrementalTuningDown:
		c.IncrementalTuningDown()
	case actions.KeyerShiftSpeed:
		amount, err := shiftAmount(params, keyer.DefaultSpeedShift)
		if err != nil {
			return err
		}
		c.KeyerShiftSpeed(amount)
	case actions.KeyerSpeedUp:
		c.KeyerSpeedUp()
	case actions.KeyerSpeedDown:
		c.KeyerSpeedDown()
	case actions.EntryClear:
		c.ClearEntryFields()
	case actions.EntryGotoEntryField:
		c.GotoEntryFields()
	case actions.EntryEditLastQSO:
		c.EditLastQSO()
	case actions.EntryRefreshPrediction:
		c.RefreshPrediction()
	case actions.EntrySelectBestMatch:
		c.Entry.SelectBestMatchOnFrequency()
	case actions.EntryLogQSO:
		c.LogQSO()
	case actions.EntryStartParrot:
		c.StartParrot()
	case actions.EntryNextESMStep:
		c.Entry.NextESMStep()
	case actions.EntryToggleFocusedVFO:
		c.Entry.ToggleFocusedVFO()
	case actions.EntryFocusVFO1:
		c.Entry.FocusVFO1()
	case actions.EntryFocusVFO2:
		c.Entry.FocusVFO2()
	case actions.EntryLogVFO1:
		c.Entry.LogVFO(model.VFO1)
	case actions.EntryLogVFO2:
		c.Entry.LogVFO(model.VFO2)
	case actions.EntryClearVFO1:
		c.Entry.ClearVFO(model.VFO1)
	case actions.EntryClearVFO2:
		c.Entry.ClearVFO(model.VFO2)
	case actions.EntryOfferQTC:
		c.OfferQTC()
	case actions.EntryRequestQTC:
		c.RequestQTC()
	case actions.BandmapMark:
		c.MarkInBandmap()
	case actions.BandmapMarkWithNumber:
		number, err := markerNumber(params)
		if err != nil {
			return err
		}
		c.MarkWithNumberInBandmap(number)
	case actions.BandmapDeleteMarker:
		c.DeleteMarker()
	case actions.BandmapIgnoreSpot:
		c.IgnoreSpot()
	case actions.BandmapRestoreSpot:
		c.RestoreSpot()
	case actions.BandmapGotoHighestValueSpot:
		c.GotoHighestValueSpot()
	case actions.BandmapGotoNearestSpot:
		c.GotoNearestSpot()
	case actions.BandmapGotoNextSpotUp:
		c.GotoNextSpotUp()
	case actions.BandmapGotoNextSpotDown:
		c.GotoNextSpotDown()
	case actions.BandmapGotoCQFrequency:
		c.GotoCQFrequency()
	case actions.BandmapGotoNumberedMarker:
		number, err := markerNumber(params)
		if err != nil {
			return err
		}
		c.GotoNumberedMarker(number)
	case actions.WindowShowQSOs:
		c.ShowQSOs()
	case actions.WindowShowQTCs:
		c.ShowQTCs()
	case actions.WindowShowScoreGraph:
		c.ShowScoreGraph()
	case actions.WindowShowScoreTable:
		c.ShowScoreTable()
	case actions.WindowShowRate:
		c.ShowRate()
	case actions.WindowShowSpots:
		c.ShowSpots()
	case actions.WindowShowBandMatrix:
		c.ShowBandMatrix()
	case actions.WindowShowClock:
		c.ShowClock()
	case actions.KeyerSendMacro1:
		c.Keyer.SendMacro(0)
	case actions.KeyerSendMacro2:
		c.Keyer.SendMacro(1)
	case actions.KeyerSendMacro3:
		c.Keyer.SendMacro(2)
	case actions.KeyerSendMacro4:
		c.Keyer.SendMacro(3)
	default:
		return fmt.Errorf("unknown action: %s", id)
	}
	return nil
}

type vfoBandSwitcher struct {
	vfos []*vfo.VFO
}

func (s *vfoBandSwitcher) SetVFOBand(id model.VFOID, band model.Band) {
	if int(id) < 0 || int(id) >= len(s.vfos) {
		return
	}
	s.vfos[id].SetBand(band)
}
