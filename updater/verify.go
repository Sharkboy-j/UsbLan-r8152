package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

const (
	repository  = "Sharkboy-j/UsbLan-r8152"
	packageDir  = "/var/packages/USBLan"
	maxManifest = 64 << 10
	maxBundle   = 192 << 10
	maxPackage  = 64 << 20
)

// Корень доверия Sigstore из TUF хранится в установщике отдельно от релиза.
//
//go:embed trusted_root.json
var trustedRoot []byte

var (
	versionPattern  = regexp.MustCompile(`^([0-9]{1,10})\.([0-9]{1,10})\.([0-9]{1,10})-([0-9]{1,10})$`)
	platformPattern = regexp.MustCompile(`^[a-z0-9]+$`)
	errUnverified   = errors.New("release verification failed")
)

type packageInfo struct{ Version, Arch string }

type releaseProof struct {
	Tag, Version     string
	Manifest, Bundle []byte
}

func parseVersion(version string) ([4]int, bool) {
	var numbers [4]int
	parts := versionPattern.FindStringSubmatch(version)
	if parts == nil {
		return numbers, false
	}
	for i, part := range parts[1:] {
		n, err := strconv.ParseUint(part, 10, 31)
		if err != nil {
			return numbers, false
		}
		numbers[i] = int(n)
	}
	return numbers, true
}

func newer(version, installed string) bool {
	next, ok := parseVersion(version)
	current, valid := parseVersion(installed)
	return ok && valid && next[3] > current[3] && slices.Compare(next[:3], current[:3]) >= 0
}

func matchesTag(tag, version string) bool {
	_, valid := parseVersion(version)
	short, _, _ := strings.Cut(version, "-")
	number := strings.TrimPrefix(tag, "v")
	return valid && (number == version || number == short)
}

func parseInfo(raw []byte) (packageInfo, error) {
	fields := make(map[string]string)
	for line := range strings.SplitSeq(string(raw), "\n") {
		key, content, found := strings.Cut(line, "=")
		if found && (key == "package" || key == "arch" || key == "version") {
			if _, duplicate := fields[key]; duplicate {
				return packageInfo{}, errUnverified
			}
			decoded, err := strconv.Unquote(content)
			if err != nil {
				return packageInfo{}, errUnverified
			}
			fields[key] = decoded
		}
	}
	info := packageInfo{Version: fields["version"], Arch: fields["arch"]}
	_, valid := parseVersion(info.Version)
	if fields["package"] != "USBLan" || platformPattern.MatchString(info.Arch) == false || valid == false {
		return packageInfo{}, errUnverified
	}
	return info, nil
}

func installedPackage() (packageInfo, error) {
	raw, err := os.ReadFile(packageDir + "/INFO")
	if err != nil {
		return packageInfo{}, err
	}
	return parseInfo(raw)
}

func verifySignature(tag string, manifest, proof []byte) error {
	trust, err := root.NewTrustedRootFromJSON(trustedRoot)
	if err != nil {
		return err
	}
	verifier, err := verify.NewVerifier(trust, verify.WithSignedCertificateTimestamps(1),
		verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	if err != nil {
		return err
	}
	identity, err := verify.NewShortCertificateIdentity("https://token.actions.githubusercontent.com", "",
		"https://github.com/"+repository+"/.github/workflows/release.yml@refs/tags/"+tag, "")
	if err != nil {
		return err
	}
	// Числовые ID защищают от повторной регистрации того же имени на GitHub.
	identity.SourceRepositoryIdentifier = "1516897395"
	identity.SourceRepositoryOwnerIdentifier = "13855710"
	identity.BuildTrigger = "push"
	var signed bundle.Bundle
	if err := signed.UnmarshalJSON(proof); err != nil {
		return err
	}
	_, err = verifier.Verify(&signed, verify.NewPolicy(verify.WithArtifact(bytes.NewReader(manifest)),
		verify.WithCertificateIdentity(identity)))
	return err
}

func (proof releaseProof) filename(platform string) string {
	return "USBLan-" + platform + "-" + proof.Version + "_7.4.spk"
}

func (proof releaseProof) verifiedDigest(current packageInfo) ([]byte, error) {
	if newer(proof.Version, current.Version) == false || matchesTag(proof.Tag, proof.Version) == false ||
		len(proof.Manifest) > maxManifest || len(proof.Bundle) > maxBundle {
		return nil, errUnverified
	}
	if err := verifySignature(proof.Tag, proof.Manifest, proof.Bundle); err != nil {
		return nil, fmt.Errorf("%w: %v", errUnverified, err)
	}
	var digest []byte
	for line := range strings.SplitSeq(string(proof.Manifest), "\n") {
		checksum, name, ok := strings.Cut(line, "  ")
		if ok && name == proof.filename(current.Arch) {
			decoded, err := hex.DecodeString(checksum)
			if digest != nil || err != nil || len(decoded) != sha256.Size {
				return nil, errUnverified
			}
			digest = decoded
		}
	}
	if digest == nil {
		return nil, errUnverified
	}
	return digest, nil
}

// После проверки SHA-256 сверяем метаданные внутри SPK, не распаковывая его в файловую систему.
func inspectPackage(file *os.File, expected packageInfo) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	archive := tar.NewReader(file)
	found := false
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if header.Name != "INFO" {
			continue
		}
		if found || header.Typeflag != tar.TypeReg || header.Size > maxManifest {
			return errUnverified
		}
		raw, err := io.ReadAll(archive)
		if err != nil {
			return err
		}
		info, err := parseInfo(raw)
		if err != nil || info != expected {
			return errUnverified
		}
		found = true
	}
	if found == false {
		return errUnverified
	}
	return nil
}
