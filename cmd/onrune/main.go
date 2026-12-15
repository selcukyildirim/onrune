package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"onrune/internal/engine"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: onrune validate MANIFEST | onrune demo MANIFEST GOAL")
		os.Exit(2)
	}
	f, e := os.Open(os.Args[2])
	if e != nil {
		log.Fatal(e)
	}
	defer f.Close()
	m, e := engine.Load(f)
	if e != nil {
		log.Fatal(e)
	}
	switch os.Args[1] {
	case "validate":
		fmt.Println("Valid manifest. Goals:", m.GoalNames())
	case "demo":
		if len(os.Args) != 4 {
			log.Fatal("goal required")
		}
		s := engine.NewSession(os.Args[3])
		allowed := engine.Allowlist{}
		for _, c := range m.Capabilities {
			allowed[c.ID] = true
		}
		d := engine.Demo{Manifest: m}
		rt := engine.Runtime{Manifest: m, Policy: allowed, Executor: d, Verifier: d}
		in := bufio.NewScanner(os.Stdin)
		for {
			step, e := m.Next(s)
			if e != nil {
				log.Fatal(e)
			}
			switch step.Kind {
			case "ask":
				fmt.Printf("%s (%s): ", step.Component.Label, step.Component.Type)
				if !in.Scan() {
					return
				}
				var v any = in.Text()
				if step.Component.Type != "string" && step.Component.Type != "select" {
					if e = json.Unmarshal([]byte(in.Text()), &v); e != nil {
						fmt.Println("Invalid input")
						continue
					}
				}
				if e = m.Answer(s, step.Field, v); e != nil {
					fmt.Println(e)
				}
			case "execute":
				if step.Approval {
					fmt.Printf("Approve simulated %s? [y/N] ", step.Action)
					if !in.Scan() || strings.ToLower(in.Text()) != "y" {
						fmt.Println("Stopped; approval not granted")
						return
					}
				}
				id := "cli-" + step.Action
				a, _, err := rt.Prepare(context.Background(), s, id)
				if err != nil {
					log.Fatal(err)
				}
				if e = rt.Run(context.Background(), s, id, engine.Approval{Bound: engine.Fingerprint(a)}); e != nil {
					log.Fatal(e)
				}
				fmt.Println("Simulated:", step.Action)
			case "complete":
				fmt.Println("Demo goal reached (no external API calls).")
				return
			}
		}
	default:
		log.Fatal("unknown command")
	}
}
