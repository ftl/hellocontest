package cluster

import (
	"log"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ftl/clusterix"
	"github.com/ftl/hamradio"
	"github.com/ftl/hamradio/bandplan"
	"github.com/ftl/hamradio/dxcc"

	"github.com/ftl/hellocontest/core/model"
	"github.com/ftl/hellocontest/core/network"
)

const (
	traceClusterix = false
	defaultPort    = 7300
)

type Bandmap interface {
	Add(model.Spot)
	Remove(model.Spot)
}

type DXCCFinder interface {
	Find(string) (dxcc.Prefix, bool)
}

type View interface {
	AddSpotSourceEntry(name string)
	SetSpotSourceEnabled(name string, enabled bool)
}

type Clusters struct {
	clusters []*cluster
	bandmap  Bandmap
	bandplan bandplan.Bandplan
	entities DXCCFinder

	callsignParser model.CallsignParser

	view          View
	asyncRunner   model.AsyncRunner
	ignoreUpdates bool

	valid       bool
	myCallsign  model.Callsign
	myCountry   string
	myContinent string
}

func NewClusters(sources []model.SpotSource, bandmap Bandmap, bandplan bandplan.Bandplan, entities DXCCFinder, clock model.Clock, spotLifetime time.Duration, asyncRunner model.AsyncRunner, callsignParser model.CallsignParser) *Clusters {
	if asyncRunner == nil {
		asyncRunner = func(f func()) { f() }
	}
	result := &Clusters{
		clusters:    make([]*cluster, 0, len(sources)),
		bandmap:     bandmap,
		bandplan:    bandplan,
		entities:    entities,
		asyncRunner: asyncRunner,

		callsignParser: callsignParser,
	}

	for _, spotSource := range sources {
		var cluster *cluster
		switch {
		case isDemoSource(spotSource.Name):
			cluster = newDemoCluster(result, spotSource, bandmap, bandplan, clock)
		case spotSource.Protocol == model.SDRainerProtocol:
			cluster = newSDRainerCluster(result, spotSource, bandmap, bandplan, clock, spotLifetime)
		default:
			cluster = newClusterixCluster(result, spotSource, bandmap, bandplan, clock)
		}
		result.clusters = append(result.clusters, cluster)
	}

	return result
}

func isDemoSource(name string) bool {
	return strings.ToLower(strings.TrimSpace(name)) == "demo"
}

// SetBandplan swaps the bandplan used for band lookups, including in the
// already-created child clusters. Subsequent lookups use the new plan.
func (c *Clusters) SetBandplan(bandplan bandplan.Bandplan) {
	c.bandplan = bandplan
	for _, cluster := range c.clusters {
		cluster.bandplan = bandplan
	}
}

func (c *Clusters) cluster(name string) *cluster {
	normalizedName := strings.ToLower(name)
	for _, cluster := range c.clusters {
		if strings.ToLower(cluster.source.Name) == normalizedName {
			return cluster
		}
	}
	return nil
}

func (c *Clusters) Valid() bool {
	return c.valid
}

func (c *Clusters) StationChanged(station model.Station) {
	c.myCallsign = station.Callsign
	entity, ok := c.entities.Find(c.myCallsign.String())
	if !ok {
		c.myCountry = ""
		c.myContinent = ""
		c.valid = false
		return
	}
	c.myCountry = entity.PrimaryPrefix
	c.myContinent = entity.Continent
	c.valid = true
}

func (c *Clusters) SetView(view View) {
	c.view = view
	c.onUIThread(func() {
		c.doIgnoreUpdates(func() {
			for _, cluster := range c.clusters {
				view.AddSpotSourceEntry(cluster.source.Name)
			}
		})
	})
}

// onUIThread runs the update of the view in the thread of the user interface. The clusters connect
// and disconnect in their own goroutines, and a widget belongs to one thread.
func (c *Clusters) onUIThread(f func()) {
	c.asyncRunner(f)
}

func (c *Clusters) doIgnoreUpdates(f func()) {
	c.ignoreUpdates = true
	defer func() {
		c.ignoreUpdates = false
	}()
	f()
}

func (c *Clusters) SetSpotSourceEnabled(name string, enabled bool) {
	if c.ignoreUpdates {
		return
	}

	cluster := c.cluster(name)
	if cluster == nil {
		log.Printf("Cluster %s not found", name)
		return
	}

	var err error
	if enabled {
		err = cluster.Enable()
		if err != nil {
			log.Printf("Cannot enable cluster %s: %v", name, err)
		}
	} else {
		err = cluster.Disable()
		if err != nil {
			log.Printf("Cannot disable cluster %s: %v", name, err)
		}
	}

	if err != nil && c.view != nil {
		c.onUIThread(func() {
			c.doIgnoreUpdates(func() {
				c.view.SetSpotSourceEnabled(name, cluster.Active())
			})
		})
	}
}

func (c *Clusters) clusterConnected(name string, connected bool) {
	var status string
	if connected {
		status = "connected"
	} else {
		status = "disconnected"
	}
	log.Printf("Cluster %s %s", name, status)

	if c.view != nil {
		c.onUIThread(func() {
			c.doIgnoreUpdates(func() {
				c.view.SetSpotSourceEnabled(name, connected)
			})
		})
	}
}

type ConnectionState int

const (
	Disconnected ConnectionState = iota
	ConnectionPending
	Connected
)

type clusterClient interface {
	Connected() bool
	Notify(any)
	Disconnect()
}

type openClusterFunc func(host *net.TCPAddr, username string, password string, trace bool) (clusterClient, error)

type cluster struct {
	parent   *Clusters
	source   model.SpotSource
	bandmap  Bandmap
	bandplan bandplan.Bandplan
	clock    model.Clock

	client          clusterClient
	clientMutex     *sync.RWMutex
	openCluster     openClusterFunc
	connectionState ConnectionState
	hostAddress     *net.TCPAddr
	// retryInterval repeats a connection attempt while the source is enabled. A source with no
	// retry interval connects one time and needs a manual enable after a lost connection.
	retryInterval time.Duration
}

func newCluster(parent *Clusters, source model.SpotSource, bandmap Bandmap, bandplan bandplan.Bandplan, clock model.Clock, openCluster openClusterFunc) *cluster {
	return &cluster{
		parent:   parent,
		source:   source,
		bandmap:  bandmap,
		bandplan: bandplan,
		clock:    clock,

		clientMutex:     &sync.RWMutex{},
		connectionState: Disconnected,
		openCluster:     openCluster,
	}
}

func (c *cluster) Active() bool {
	c.clientMutex.RLock()
	defer c.clientMutex.RUnlock()
	return c.connectionState == Connected
}

func (c *cluster) Enable() error {
	c.clientMutex.Lock()
	defer c.clientMutex.Unlock()

	if c.connectionState != Disconnected {
		return nil
	}

	hostAddress, err := network.ParseTCPAddr(c.source.HostAddress, defaultPort)
	if err != nil {
		return err
	}
	c.hostAddress = hostAddress
	c.connectionState = ConnectionPending

	go c.connect(hostAddress)

	return nil
}

// connect tries to open the connection until it succeeds, the user disables the source, or the
// source has no retry interval.
func (c *cluster) connect(hostAddress *net.TCPAddr) {
	for {
		client, err := c.openCluster(hostAddress, c.source.Username, c.source.Password, traceClusterix)
		if c.clientOpened(client, err) {
			return
		}

		log.Printf("Retrying the connection to cluster %s in %v", c.source.Name, c.retryInterval)
		time.Sleep(c.retryInterval)
		if !c.retrying() {
			return
		}
	}
}

// clientOpened takes the result of one connection attempt, and it says if the attempts stop. The
// parent hears about the result after the lock is free, because it goes to the user interface.
func (c *cluster) clientOpened(client clusterClient, err error) bool {
	connected, stop := c.applyClientOpened(client, err)
	c.parent.clusterConnected(c.source.Name, connected)
	return stop
}

func (c *cluster) applyClientOpened(client clusterClient, err error) (bool, bool) {
	c.clientMutex.Lock()
	defer c.clientMutex.Unlock()

	if err != nil {
		log.Printf("Connection to cluster %s failed: %v", c.source.Name, err)
		c.client = nil
		if c.retryInterval == 0 {
			c.connectionState = Disconnected
		}
		return false, c.retryInterval == 0
	}
	if c.connectionState == Disconnected {
		log.Printf("Connection to cluster %s aborted", c.source.Name)
		client.Disconnect()
		return false, true
	}

	c.client = client
	c.client.Notify(c)
	c.connectionState = Connected
	return true, true
}

func (c *cluster) retrying() bool {
	c.clientMutex.RLock()
	defer c.clientMutex.RUnlock()
	return c.connectionState == ConnectionPending
}

func (c *cluster) Disable() error {
	c.clientMutex.Lock()
	defer c.clientMutex.Unlock()

	if c.connectionState == Disconnected {
		return nil
	}
	c.connectionState = Disconnected
	if c.client != nil {
		c.client.Disconnect()
		c.client = nil
	}

	return nil
}

func (c *cluster) Connected(connected bool) {
	go func() {
		c.clientMutex.Lock()
		reconnect := false
		if connected {
			c.connectionState = Connected
		} else {
			c.client = nil
			// a source with a retry interval waits for the next connection instead of
			// waiting for the user
			reconnect = c.retryInterval > 0 && c.connectionState == Connected
			if reconnect {
				c.connectionState = ConnectionPending
			} else {
				c.connectionState = Disconnected
			}
		}
		hostAddress := c.hostAddress
		c.clientMutex.Unlock()

		// the retry runs in its own goroutine, so that it does not wait for the user
		// interface
		if reconnect {
			go c.connect(hostAddress)
		}

		c.parent.clusterConnected(c.source.Name, connected)
	}()
}

func (c *cluster) DX(msg clusterix.DXMessage) {
	if !c.isSpotterRelevant(msg.Spotter) {
		return
	}

	spot := model.Spot{
		Call:      msg.Call,
		Frequency: model.Frequency(msg.Frequency),
		Band:      toCoreBand(c.parent.bandplan.ByFrequency(hamradio.Frequency(msg.Frequency)).Name),
		Mode:      c.inferCoreMode(msg),
		Time:      msg.Time,
		Source:    c.source.Type,
		SNR:       parseSNR(msg.Text),
	}
	if c.source.IgnoreTimestamp {
		spot.Time = c.clock.Now()
	}
	c.bandmap.Add(spot)
}

func (c *cluster) isSpotterRelevant(spotter string) bool {
	spotterCountry, spotterContinent, ok := c.findSpotterRegion(spotter)
	if !ok {
		return true // better safe than sorry, for now
	}

	switch c.source.Filter {
	case model.AllSpots:
		return true
	case model.OwnContinentSpotsOnly:
		return spotterContinent == c.parent.myContinent
	case model.OwnCountrySpotsOnly:
		return spotterCountry == c.parent.myCountry
	default:
		return false
	}
}

func (c *cluster) findSpotterRegion(spotter string) (string, string, bool) {
	before, _, ok0 := strings.Cut(spotter, "-")
	var spotterCallString string
	if !ok0 {
		spotterCallString = spotter
	} else {
		spotterCallString = before
	}
	spotterCall, err := c.parent.callsignParser.Parse(spotterCallString)
	if err != nil {
		return "", "", false
	}
	prefix, ok := c.parent.entities.Find(spotterCall.String())
	if !ok {
		return "", "", false
	}
	return prefix.PrimaryPrefix, prefix.Continent, true
}

// snrExpression finds the signal to noise ratio in the comment of a spot. A skimmer writes it as
// "CW 25 dB 24 WPM CQ".
var snrExpression = regexp.MustCompile(`(?i)(-?\d+)\s*dB`)

// parseSNR gives 0 when the comment holds no signal to noise ratio.
func parseSNR(text string) float64 {
	match := snrExpression.FindStringSubmatch(text)
	if match == nil {
		return 0
	}
	result, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0
	}
	return result
}

func (c *cluster) inferCoreMode(msg clusterix.DXMessage) model.Mode {
	text := strings.ToLower(strings.TrimSpace(msg.Text))
	switch {
	case strings.Contains(text, "cw"):
		return model.ModeCW
	case strings.Contains(text, "rtty"):
		return model.ModeRTTY
	case strings.Contains(text, "psk"):
		return model.ModeDigital
	case strings.Contains(text, "ft8"):
		return model.ModeDigital
	case strings.Contains(text, "ft4"):
		return model.ModeDigital
	case strings.Contains(text, "jt9"):
		return model.ModeDigital
	case strings.Contains(text, "jt65"):
		return model.ModeDigital
	default:
		return c.modeFromFrequency(model.Frequency(msg.Frequency))
	}
}

func (c *cluster) modeFromFrequency(f model.Frequency) model.Mode {
	frequency := hamradio.Frequency(f)
	band := c.bandplan.ByFrequency(frequency)
	if band.Name == bandplan.BandUnknown {
		return model.NoMode
	}

	for _, portion := range band.Portions {
		if portion.Contains(frequency) {
			return model.Mode(portion.Mode)
		}
	}
	return model.NoMode
}

func toCoreBand(bandName bandplan.BandName) model.Band {
	if bandName == bandplan.BandUnknown {
		return model.NoBand
	}
	return model.Band(bandName)
}

func newClusterixCluster(parent *Clusters, source model.SpotSource, bandmap Bandmap, bandplan bandplan.Bandplan, clock model.Clock) *cluster {
	return newCluster(parent, source, bandmap, bandplan, clock, openClusterix(parent.callsignParser))
}

func openClusterix(callsignParser model.CallsignParser) openClusterFunc {
	return func(host *net.TCPAddr, username string, password string, trace bool) (clusterClient, error) {
		return clusterix.Open(host, username, password, trace, clusterix.WithCallsignParser(callsignParser))
	}
}

func newDemoCluster(parent *Clusters, source model.SpotSource, bandmap Bandmap, bandplan bandplan.Bandplan, clock model.Clock) *cluster {
	return newCluster(parent, source, bandmap, bandplan, clock, openDemoCluster(bandmap, clock))
}

func openDemoCluster(bandmap Bandmap, clock model.Clock) openClusterFunc {
	return func(host *net.TCPAddr, username string, password string, trace bool) (clusterClient, error) {
		result := &demoCluster{
			clock:     clock,
			connected: true,
			bandmap:   bandmap,
			spots: []model.Spot{
				{
					Call:      model.MustParseCallsign("W1WA"),
					Frequency: 7012000,
					Band:      model.Band40m,
					Mode:      model.ModeCW,
					Source:    model.ClusterSpot,
				},
				{
					Call:      model.MustParseCallsign("DA0BCC"),
					Frequency: 7013700,
					Band:      model.Band40m,
					Mode:      model.ModeCW,
					Source:    model.RBNSpot,
				},
				{
					Call:      model.MustParseCallsign("DA0HQ"),
					Frequency: 7012300,
					Band:      model.Band40m,
					Mode:      model.ModeCW,
					Source:    model.SkimmerSpot,
				},
				{
					Call:      model.MustParseCallsign("G0ABC"),
					Frequency: 7015000,
					Band:      model.Band40m,
					Mode:      model.ModeCW,
					Source:    model.ManualSpot,
				},
				{
					Call:      model.MustParseCallsign("PA0ABC"),
					Frequency: 7019000,
					Band:      model.Band40m,
					Mode:      model.ModeCW,
					Source:    model.WorkedSpot,
				},
			},
		}
		return result, nil
	}
}

type demoCluster struct {
	clock     model.Clock
	listeners []any
	connected bool
	bandmap   Bandmap
	spots     []model.Spot
}

func (c *demoCluster) emitConnected() {
	for _, l := range c.listeners {
		if listener, ok := l.(clusterix.ConnectionListener); ok {
			listener.Connected(c.connected)
		}
	}
}

func (c *demoCluster) emitDemoSpots() {
	now := c.clock.Now()
	for i, spot := range c.spots {
		spot.Time = now.Add(-1 * time.Duration(i) * time.Minute)
		c.bandmap.Add(spot)
	}
}

func (c *demoCluster) Connected() bool {
	return c.connected
}

func (c *demoCluster) Notify(listener any) {
	c.listeners = append(c.listeners, listener)
	c.emitConnected()
	c.emitDemoSpots()
}

func (c *demoCluster) Disconnect() {
	c.connected = false
	c.emitConnected()
}
