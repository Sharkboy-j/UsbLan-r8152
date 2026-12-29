package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	socketPath    = "/run/usblan-update.sock"
	statusPath    = "/run/usblan-update.json"
	manifestName  = "SHA256SUMS"
	signatureName = "SHA256SUMS.sigstore.json"
)

type result struct {
	Current string `json:",omitempty"`
	State   string
	Ready   bool
	Latest  string `json:",omitempty"`
}

func status(current packageInfo) result {
	state := result{Current: current.Version, State: "idle"}
	socket, err := os.Stat(socketPath)
	state.Ready = err == nil && socket.Mode()&os.ModeSocket != 0
	if raw, err := os.ReadFile(statusPath); err == nil {
		var last result
		if json.Unmarshal(raw, &last) == nil {
			// Если systemd прервал установку, не оставляем интерфейс в вечном ожидании.
			if last.State == "installing" {
				info, err := os.Stat(statusPath)
				if err != nil || time.Since(info.ModTime()) > 6*time.Minute {
					last.State = "failed"
				}
			}
			state.State, state.Latest = last.State, last.Latest
		}
	}
	return state
}

func download(ctx context.Context, address string, limit int64) ([]byte, error) {
	client := http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) < 4 && req.URL.Scheme == "https" && req.URL.User == nil {
			switch req.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errUnverified
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "USBLan-Update")
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK || response.ContentLength > limit {
		return nil, errors.New("GitHub response unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("release asset unavailable")
	}
	return raw, nil
}

// Из ответа GitHub берём только тег и имена файлов. Все адреса формируем сами.
func latest(ctx context.Context, current packageInfo) (releaseProof, error) {
	var proof releaseProof
	raw, err := download(ctx, "https://api.github.com/repos/"+repository+"/releases/latest", 1<<20)
	if err != nil {
		return proof, err
	}
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct{ Name string }
	}
	if json.Unmarshal(raw, &release) != nil || release.Draft || release.Prerelease {
		return proof, errUnverified
	}
	proof.Tag = release.Tag
	prefix := "USBLan-" + current.Arch + "-"
	var hasManifest, hasSignature bool
	for _, asset := range release.Assets {
		switch asset.Name {
		case manifestName:
			hasManifest = true
		case signatureName:
			hasSignature = true
		default:
			if strings.HasPrefix(asset.Name, prefix) && strings.HasSuffix(asset.Name, "_7.4.spk") {
				candidate := strings.TrimSuffix(strings.TrimPrefix(asset.Name, prefix), "_7.4.spk")
				if proof.Version != "" || matchesTag(proof.Tag, candidate) == false {
					return proof, errUnverified
				}
				proof.Version = candidate
			}
		}
	}
	if proof.Version == "" {
		return proof, errUnverified
	}
	if newer(proof.Version, current.Version) == false {
		return proof, nil
	}
	if hasManifest == false || hasSignature == false {
		return proof, errUnverified
	}
	proof.Manifest, err = download(ctx, proof.address(manifestName), maxManifest)
	if err != nil {
		return proof, err
	}
	proof.Bundle, err = download(ctx, proof.address(signatureName), maxBundle)
	return proof, err
}

func (proof releaseProof) address(name string) string {
	return "https://github.com/" + repository + "/releases/download/" + proof.Tag + "/" + name
}

func requestInstall(proof releaseProof, spk []byte) string {
	address := net.UnixAddr{Name: socketPath, Net: "unix"}
	conn, err := net.DialUnix("unix", nil, &address)
	if err != nil {
		return "disabled"
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(6 * time.Second))
	// Передаём сами байты, чтобы установщик не открывал пути, заданные пользователем.
	if json.NewEncoder(conn).Encode(proof) != nil {
		return "failed"
	}
	if _, err := conn.Write(spk); err != nil || conn.CloseWrite() != nil {
		return "failed"
	}
	var reply result
	if json.NewDecoder(io.LimitReader(conn, 1024)).Decode(&reply) != nil {
		return "failed"
	}
	return reply.State
}

func update(action, requested string) result {
	current, err := installedPackage()
	if err != nil {
		return result{State: "unavailable"}
	}
	state := status(current)
	if action == "status" || state.State == "installing" {
		return state
	}
	state.Latest = ""
	if action == "install" && state.Ready == false {
		state.State = "disabled"
		return state
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	proof, err := latest(ctx, current)
	switch {
	case errors.Is(err, errUnverified):
		state.State = "unverified"
	case err != nil:
		state.State = "unavailable"
	case action == "install" && requested != proof.Version:
		state.State = "unverified"
	case newer(proof.Version, current.Version) == false:
		state.State = "current"
	default:
		digest, err := proof.verifiedDigest(current)
		if err != nil {
			state.State = "unverified"
			return state
		}
		state.State, state.Latest = "available", proof.Version
		if action == "install" {
			spk, err := download(ctx, proof.address(proof.filename(current.Arch)), maxPackage)
			hash := sha256.Sum256(spk)
			switch {
			case err != nil:
				state.State = "unavailable"
			case bytes.Equal(hash[:], digest) == false:
				state.State = "unverified"
			default:
				state.State = requestInstall(proof, spk)
			}
		}
	}
	return state
}
