package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	natpmp "github.com/jackpal/go-nat-pmp"
)

var (
	qbitHost      = getEnv("QBIT_HOST", "127.0.0.1")
	qbitPort      = getEnv("QBIT_PORT", "8080")
	qbitUser      = getEnv("QBIT_USER", "admin")
	qbitPass      = getEnv("QBIT_PASS", "changeme")
	gatewayStr    = getEnv("NATPMP_GATEWAY", "10.2.0.1")
	refreshEvery  = 40 * time.Second
)

var (
	httpClient     *http.Client
	sidCookie      string
	currentPort    string
	workingGateway net.IP
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func logMsg(format string, args ...interface{}) {
	t := time.Now().Format("2006-01-02 15:04:05")
	fmt.Printf("[%s] %s\n", t, fmt.Sprintf(format, args...))
}

func initClient() {
	httpClient = &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
		},
	}
}

func loginToQbit() bool {
	form := url.Values{}
	form.Set("username", qbitUser)
		form.Set("password", qbitPass)

			resp, err := httpClient.PostForm(fmt.Sprintf("http://%s:%s/api/v2/auth/login", qbitHost, qbitPort), form)
			if err != nil {
				logMsg("Login error: %v", err)
				return false
			}
			defer resp.Body.Close()

			for _, c := range resp.Cookies() {
				if c.Name == "SID" {
					sidCookie = c.Value
					return true
				}
			}
			return resp.StatusCode == 204
}

func updateQbitPort(port string) bool {
	jsonPayload := fmt.Sprintf(`{"listen_port":%s,"random_port":false,"upnp":false}`, port)

	form := url.Values{}
	form.Set("json", jsonPayload)

		req, _ := http.NewRequest("POST",
					  fmt.Sprintf("http://%s:%s/api/v2/app/setPreferences", qbitHost, qbitPort),
					  strings.NewReader(form.Encode()))

		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		if sidCookie != "" {
			req.AddCookie(&http.Cookie{Name: "SID", Value: sidCookie})
		}

		resp, err := httpClient.Do(req)
		if err != nil {
			logMsg("Update error: %v", err)
			return false
		}
		defer resp.Body.Close()

		if resp.StatusCode == 200 {
			logMsg("✅ Successfully updated qBittorrent port to %s", port)
			return true
		}

		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			logMsg("qBittorrent requires re-authentication (HTTP %d). Skipping update.", resp.StatusCode)
			return false
		}

		body, _ := io.ReadAll(resp.Body)
		logMsg("Update failed (HTTP %d): %s", resp.StatusCode, string(body))
		return false
}

func getForwardedPort() (string, error) {
	gateways := []net.IP{workingGateway, net.ParseIP(gatewayStr), net.ParseIP("10.2.0.2"), net.ParseIP("10.2.0.1")}

	for _, gw := range gateways {
		if gw == nil {
			continue
		}
		client := natpmp.NewClientWithTimeout(gw, 20*time.Second)
		result, err := client.AddPortMapping("tcp", 0, 0, 60)
		if err == nil {
			workingGateway = gw
			return strconv.Itoa(int(result.MappedExternalPort)), nil
		}
	}
	return "", fmt.Errorf("failed to contact NAT-PMP gateway")
}

func main() {
	logMsg("=== ProtonVPN → qBittorrent Port Sync started ===")
	initClient()

	// Login once at startup
	if loginToQbit() {
		logMsg("Logged in successfully at startup")
	} else {
		logMsg("Initial login not required (bypass mode)")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sigChan
		logMsg("Shutdown signal received, exiting cleanly...")
		cancel()
	}()

	ticker := time.NewTicker(refreshEvery)
	defer ticker.Stop()

	for {
		select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				port, err := getForwardedPort()
				if err != nil {
					logMsg("NAT-PMP error: %v", err)
					continue
				}
				if port != currentPort {
					updateQbitPort(port)
					currentPort = port
				}
		}
	}
}
