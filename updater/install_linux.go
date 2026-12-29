package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

const synopkg = "/usr/syno/bin/synopkg"

func recordState(state, version string) error {
	file, err := os.CreateTemp("/run", ".usblan-update-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	err = json.NewEncoder(file).Encode(result{State: state, Latest: version})
	if err == nil {
		err = file.Chmod(0644)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), statusPath)
}

func receivePackage(conn net.Conn, path string) (packageInfo, error) {
	var expected packageInfo
	current, err := installedPackage()
	if err != nil {
		return expected, err
	}
	// Одна JSON-строка с подписью и манифестом, затем бинарный SPK до EOF.
	reader := bufio.NewReaderSize(conn, 384<<10)
	header, err := reader.ReadSlice('\n')
	var proof releaseProof
	if err != nil || json.Unmarshal(header, &proof) != nil {
		return expected, errUnverified
	}
	digest, err := proof.verifiedDigest(current)
	if err != nil {
		return expected, err
	}
	expected = packageInfo{Arch: current.Arch, Version: proof.Version}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return expected, err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(reader, maxPackage+1))
	if err != nil || n > maxPackage || bytes.Equal(hash.Sum(nil), digest) == false {
		return expected, errUnverified
	}
	return expected, inspectPackage(file, expected)
}

func runInstaller(program string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"PATH=/usr/syno/bin:/usr/syno/sbin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root"}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func install(path string, expected packageInfo) string {
	current, err := installedPackage()
	if err != nil || current.Arch != expected.Arch || newer(expected.Version, current.Version) == false {
		return "failed"
	}
	if runInstaller(synopkg, "install", path) != nil {
		return "failed"
	}
	actual, err := installedPackage()
	if err != nil || actual != expected {
		return "failed"
	}
	if runInstaller(packageDir+"/scripts/activate", "service-only") != nil {
		return "activation_failed"
	}
	if runInstaller(synopkg, "status", "USBLan") != nil {
		return "failed"
	}
	return "installed"
}

// systemd передаёт принятое соединение на stdin и удерживает службу до конца обновления.
func apply() {
	peer, err := unix.GetsockoptUcred(int(os.Stdin.Fd()), unix.SOL_SOCKET, unix.SO_PEERCRED)
	account, lookupErr := user.Lookup("usblan")
	if err != nil || lookupErr != nil || peer.Uid == 0 || strconv.FormatUint(uint64(peer.Uid), 10) != account.Uid {
		return
	}
	conn, err := net.FileConn(os.Stdin)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	reply := func(state string) { _ = json.NewEncoder(conn).Encode(result{State: state}) }
	stage, err := os.MkdirTemp("/tmp", "usblan-update-*")
	if err != nil {
		reply("failed")
		return
	}
	defer func() { _ = os.RemoveAll(stage) }()
	path := stage + "/USBLan.spk"
	expected, err := receivePackage(conn, path)
	if err != nil {
		if errors.Is(err, errUnverified) {
			reply("unverified")
		} else {
			reply("failed")
		}
		return
	}
	if recordState("installing", expected.Version) != nil {
		reply("failed")
		return
	}
	reply("installing")
	outcome := install(path, expected)
	if err := recordState(outcome, expected.Version); err != nil {
		_, _ = os.Stderr.WriteString(err.Error())
	}
}
