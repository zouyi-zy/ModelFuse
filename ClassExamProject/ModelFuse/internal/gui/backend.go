package gui

import (
	"context"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"modelfuse/internal/catalog"
	"modelfuse/internal/codexrelay"
	"modelfuse/internal/filememo"
	"modelfuse/internal/gateway"
	"modelfuse/internal/provider"
	"modelfuse/internal/usage"
)

// served is the gateway this process serves, nil while another modelfuse
// has it.
var served atomic.Pointer[gateway.Server]

// backendCtx ends the gateway this process serves (stopServing).
var backendCtx, endBackend = context.WithCancel(context.Background())

// serving is the gateway this process serves, until it has finished.
var serving sync.WaitGroup

// stopServing stops this process's gateway taking requests and returns
// once those in flight have finished.
func stopServing() {
	gatewayMu.Lock()
	endBackend()
	gatewayMu.Unlock()
	serving.Wait()
}

// StopServing is stopServing, for a signal Wails doesn't handle (SIGHUP:
// the terminal the app was started from closing), so the gateway drains and
// saves its idle Claude sessions before modelfuse dies of it.
func StopServing() { stopServing() }

// startBackend starts what serves the page and the agents: the gateway,
// unless another modelfuse has it (then that one serves and this one only
// shows its status, and gw is nil — until that one is gone: a modelfuse left
// running from before an update, a modelfuse serve in a terminal), and the
// model lists kept warm.
func startBackend() (gw *gateway.Server) {
	gateway.Window = true // the routing this process serves is shown on its page
	gateway.HotRoute = consoleHotRoute
	gw = serveGateway()
	go watchGateway(backendCtx, gatewayWatch)
	// the usage log parsed now, not when the tray panel first asks for
	// today's calls (CyberCaius)
	go func() {
		// its files looked at once a second, as the warm-up's (#1665)
		defer filememo.Hold()()
		usage.ReadAhead()
	}()
	// Model lists are fetched, never compiled in: whatever the agents can see
	// comes from the models.dev catalog plus each vendor's own /models answer.
	// Keep both halves warm without making the user click anything.
	go func() {
		// the copy modelfuse ships with, on a first run or over an older
		// one: models.dev may not be reachable (creeksuen on X)
		catalog.Seed()
		if catalog.Source() == "" {
			// no catalog file at all (the copy couldn't be written):
			// fetched before the lists below are made of it
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			if err := catalog.Sync(ctx); err != nil {
				log.Println("catalog:", err)
			}
			cancel()
		}
		// fetched now when stale, beside the lists below rather than
		// before them, so a models.dev that hangs holds nothing up; a
		// fetch tells the agents (catalog.Changed). Then again each day
		// it stays open, for new models' prices, and soon after a fetch
		// that failed.
		go catalog.KeepFresh()
		// ModelFuse keeps its own provider catalog. Agent model lists are
		// never synchronized into the users' existing Agent files.
		provider.FetchNew(20 * time.Second)
	}()
	return gw
}

// gatewayWatch is how often a modelfuse without the gateway looks for it gone.
const gatewayWatch = 15 * time.Second

// watchGateway takes the gateway up once the modelfuse that had it is gone,
// looking every so often until ctx ends: a watch that outlived it would
// start a gateway after this one has stopped serving.
func watchGateway(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		gatewayMu.Lock()
		if ctx.Err() == nil && served.Load() == nil {
			// gone, or an older copy of the app done with its requests
			// (otherServes): served here; else looked at again next time
			serveGatewayLocked()
		}
		gatewayMu.Unlock()
	}
}

// takenSaid: the log has said the gateway's port is taken by one that
// doesn't answer, said once until it is free again.
var takenSaid atomic.Bool

// gatewayMu keeps one start of the gateway here at a time: the watch's,
// a restart's, a take-over's (takeover.go).
var gatewayMu sync.Mutex

// servedRun ends the gateway this process serves, and is closed once it
// has, for a restart; under gatewayMu.
var servedRun struct {
	stop context.CancelFunc
	done chan struct{}
}

// serveGateway starts the gateway here when no modelfuse has it: the one
// started, or nil.
func serveGateway() *gateway.Server {
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	return serveGatewayLocked()
}

func serveGatewayLocked() *gateway.Server {
	if backendCtx.Err() != nil {
		return nil
	}
	// paused by the user (gatewaypause.go): nothing serves it until resumed
	if pausedNow() {
		return nil
	}
	if isolatedDesktopMode.Load() {
		host, port, err := net.SplitHostPort(gateway.Addr())
		if err != nil || host != "127.0.0.1" || port == "3425" || port == "0" {
			log.Print("ModelFuse requires a dedicated IPv4 loopback port, such as 3435")
			return nil
		}
	}
	// handing over, the one there is this one's predecessor, which lets go
	// once this one listens beside it
	// so is the one that handed this one its socket, still finishing its
	// requests on it (gui/handover.go)
	if !isolatedDesktopMode.Load() && !gateway.Handover && !gateway.Inherited() {
		// the Codex relay a modelfuse quitting left at the port (codexrelay)
		// lets go of it, finishing the turns it streams
		codexrelay.Leave()
		// another modelfuse serving it: said on the page when its version
		// isn't this one's, and quit when it is an older copy of the app
		// with nothing in flight (gateway_older.go)
		if o := gateway.ServedBy(); o.Running {
			if !otherServes(o) {
				return nil
			}
			// the relay the one quit may have left at the port
			codexrelay.Leave()
		}
		// a modelfuse too busy to answer the question in time (a small
		// server, one starting), or another program, has the port: a
		// second listen only fails (K.Liu on Discord: modelfuse web beside
		// the service logged "bind: address already in use")
		if gateway.Taken() {
			if !takenSaid.Swap(true) {
				log.Printf("gateway: %s is taken but doesn't answer as modelfuse yet; this modelfuse serves the gateway once it is free", gateway.URL())
				// who has it, when that can be read: the page says it too
				if h, ok := gateway.NoteHeld(); ok {
					log.Printf("gateway: %s", h.Sentence())
				}
			}
			return nil
		}
	}
	takenSaid.Store(false)
	gatewayOther.Store(nil)
	gateway.ClearHeld()
	gw := gateway.New()
	gw.Isolated = isolatedDesktopMode.Load()
	served.Store(gw)
	serving.Add(1)
	ctx, stop := context.WithCancel(backendCtx)
	done := make(chan struct{})
	servedRun.stop, servedRun.done = stop, done
	go func() {
		defer serving.Done()
		defer close(done)
		defer stop()
		if err := gw.ListenAndServe(ctx); err != nil {
			log.Println("gateway:", err)
			served.CompareAndSwap(gw, nil) // another took the port first
		}
	}()
	return gw
}
