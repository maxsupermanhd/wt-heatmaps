package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"main/frontend"
	"main/lib/imagecolorsort"
	killstorage "main/lib/killstorage-duckdb"
	"main/lib/shadowres"
	"os"
	"os/signal"
	"strconv"

	"github.com/maxsupermanhd/flexcorallib/fcl"
	goflexutils "github.com/maxsupermanhd/go-flexutils"
	"github.com/maxsupermanhd/lac/v2"
	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/google/gops/agent"
)

var bgctx, bgctxcancel = signal.NotifyContext(context.Background(), os.Interrupt)

var (
	flConfigPath = flag.String("config", "config.json", "path to config json")
	cfg          lac.Conf
	ks           *killstorage.KillsStorage
	wb           = fcl.NewWorkerPool(bgctx, 2)
)

func main() {
	flag.Parse()

	configLoad(*flConfigPath)

	must(os.WriteFile("/proc/"+strconv.Itoa(os.Getpid())+"/oom_score_adj", []byte(cfg.GetDString("1000", "oomScoreAdj")), 0644))
	log.Logger = log.Output(io.MultiWriter(
		zerolog.ConsoleWriter{Out: os.Stderr},
		&lumberjack.Logger{
			Filename: cfg.GetDString("logs/heatmaps.log", "logs", "filename"),
			MaxSize:  cfg.GetDInt(100, "logs", "maxSize"),
			Compress: true,
		}))
	log.Info().Msg("hello world")

	// a plain go build does not bundle the frontend, and the page then loads
	// with no script
	if _, err := os.Stat("static/dist/main.js"); err != nil {
		log.Warn().Err(err).Msg("no frontend bundle in static/dist, run ./build.sh")
	}

	var gopsAgentStarted bool
	if cfg.GetDBool(false, "gops") {
		if err := agent.Listen(agent.Options{}); err != nil {
			log.Err(err).Msg("gops agent listen")
		} else {
			gopsAgentStarted = true
		}
	}

	levelByColorSorter = noerr(imagecolorsort.NewImageColorSort(cfg.GetDString("./cache/tankmapcolors.json", "cacheTankmapColors"), func(level string) ([]byte, error) {
		t, ok := gameResources.TankMaps[level]
		if !ok {
			return nil, errors.New("no minimap")
		}
		f, err := gameResources.OpenMinimap("2048", t.Image)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(f)
		return b, errors.Join(err, f.Close())
	}))
	frontend.LoadNotification(cfg.GetDString("notification.html", "notification"))

	var err error

	log.Info().Msg("connecting to database")
	ks, err = killstorage.NewKillsStorage(cfg.GetDString(`wt-heatmaps.db?memory_limit=2G&threads=2&preserve_insertion_order=false`, "db"))
	if err != nil {
		log.Fatal().Err(err).Msg("db connect")
	}

	log.Info().Msg("loading game resources")
	gameFiles, err := wtcontent.NewContentDirectory(cfg.GetDString("data", "gamePath"))
	if err != nil {
		log.Fatal().Err(err).Msg("game files")
	}
	gameResources, err = shadowres.Load(cfg.GetDString("./shadow/", "resourceShadow"), gameFiles)
	if err != nil {
		log.Fatal().Err(err).Msg("game resources load")
	}

	stopHttp := goflexutils.StartBackgroundRoutine(log.Logger, "http", httpRoutine)
	stopIngest := goflexutils.StartBackgroundRoutine(log.Logger, "ingest", ingestRoutine)

	log.Info().Msg("init done")
	<-bgctx.Done()
	log.Info().Msg("shutting down")

	stopIngest()
	stopHttp()
	ks.Close()

	if gopsAgentStarted {
		agent.Close()
	}

	log.Info().Msg("bye")
}

func reportCall(fn func(), name string) {
	log.Info().Msg(name)
	fn()
	log.Info().Msg("done " + name)
}

func configLoad(configPath string) {
	var err error
	cfg, err = lac.FromFileJSON(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg = lac.NewConf()
			return
		}
		fmt.Fprintln(os.Stderr, "Failed to load config: "+err.Error())
		os.Exit(1)
		panic(err)
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func noerr[T any](ret T, err error) T {
	must(err)
	return ret
}
