// Command export writes the fully static demo bundle for the web app (CONTRACTS.md section 8):
// search-index.json, vectors.bin, and per video transcript, chapters, quiz and subtitles.
//
// From the database (after the pipeline ran):
//
//	go run ./cmd/export -db -out ../web/public/demo -videos <uuid>=loop-lecture
//
// From a folder of JSON files (no database, no server):
//
//	go run ./cmd/export -from ./demo-input -out ../web/public/demo -llm -embed fake-hash-64
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/app"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/db"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/demo"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/exporter"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("export: %v", err)
	}
}

func run() error {
	out := flag.String("out", "../web/public/demo", "output folder")
	fromDB := flag.Bool("db", false, "read videos from Postgres (DATABASE_URL)")
	videos := flag.String("videos", "", "with -db: uuid[=slug],... (default: every public ready video)")
	from := flag.String("from", "", "read {slug}/video.json + transcript.bn.json folders from this folder")
	useLLM := flag.Bool("llm", false, "with -from: make missing chapters and quizzes with LLM_PROVIDER")
	embedModel := flag.String("embed", "", "with -from: make chunk vectors with this model (fake-hash-64 or an inference model)")
	flag.Parse()

	if *fromDB == (*from != "") {
		flag.Usage()
		return errors.New("use exactly one of -db or -from")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()

	var list []demo.Video
	if *fromDB {
		pool, err := db.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		repo := store.NewPostgres(pool)
		objects, _, err := app.Storage(cfg)
		if err != nil {
			return err
		}
		var sel []exporter.Selection
		if *videos != "" {
			sel, err = exporter.ParseSelection(*videos)
		} else {
			sel, err = exporter.PublicVideos(ctx, repo)
		}
		if err != nil {
			return err
		}
		if len(sel) == 0 {
			return errors.New("no videos to export")
		}
		if list, err = exporter.FromDB(ctx, repo, objects, sel); err != nil {
			return err
		}
	} else {
		opt := exporter.DirOptions{Logf: func(f string, a ...any) { log.Printf(f, a...) }}
		if *useLLM {
			if opt.LLM, err = app.LLM(cfg); err != nil {
				return err
			}
		}
		switch *embedModel {
		case "":
		case embed.FakeModel:
			opt.Embedder = embed.Fake{}
		default:
			opt.Embedder = inference.Embedder{Client: inference.New(cfg.InferenceURL), ModelName: *embedModel}
		}
		if list, err = exporter.FromDir(ctx, *from, opt); err != nil {
			return err
		}
	}
	if err := demo.Write(*out, list, time.Now()); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote %d video(s) to %s\n", len(list), *out)
	return nil
}
