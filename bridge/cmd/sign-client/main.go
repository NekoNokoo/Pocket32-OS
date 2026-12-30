// Maintainer tool. The seed belongs offline and must never be shipped.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"pocket32.local/pocket32/bridge/internal/clientupdate"
)

func main() {
	if len(os.Args) == 4 && os.Args[1] == "verify" {
		manifest, err := os.ReadFile(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		archive, err := os.ReadFile(os.Args[3])
		if err != nil {
			log.Fatal(err)
		}
		if !clientupdate.VerifyRelease(manifest, archive) {
			log.Fatal("invalid desktop release")
		}
		fmt.Println("Verified desktop release", clientupdate.Build)
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "init" {
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			log.Fatal(err)
		}
		f, err := os.OpenFile(os.Args[2], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			log.Fatal(err)
		}
		if _, err = f.Write(key.Seed()); err != nil {
			log.Fatal(err)
		}
		if err = f.Close(); err != nil {
			log.Fatal(err)
		}
		fmt.Println(hex.EncodeToString(pub))
		return
	}
	if len(os.Args) != 4 || os.Args[1] != "sign" {
		log.Fatal("init seed-file | sign seed-file zip-file | verify manifest zip-file")
	}
	seed, err := os.ReadFile(os.Args[2])
	if err != nil || len(seed) != ed25519.SeedSize {
		log.Fatal("invalid seed")
	}
	data, err := os.ReadFile(os.Args[3])
	if err != nil {
		log.Fatal(err)
	}
	if err = json.NewEncoder(os.Stdout).Encode(clientupdate.Sign(ed25519.NewKeyFromSeed(seed), clientupdate.Build, data)); err != nil {
		log.Fatal(err)
	}
}
