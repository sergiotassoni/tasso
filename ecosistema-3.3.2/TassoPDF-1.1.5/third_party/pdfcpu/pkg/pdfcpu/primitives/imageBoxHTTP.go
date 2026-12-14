/*
	Copyright 2026 The pdfcpu Authors.

	Licensed under the Apache License, Version 2.0 (the "License");
	you may not use this file except in compliance with the License.
	You may obtain a copy of the License at

		http://www.apache.org/licenses/LICENSE-2.0

	Unless required by applicable law or agreed to in writing, software
	distributed under the License is distributed on an "AS IS" BASIS,
	WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
	See the License for the specific language governing permissions and
	limitations under the License.
*/

package primitives

import (
	"fmt"
	"net"
	"net/url"

	"github.com/pdfcpu/pdfcpu/internal/netutil"
)

func imageBoxRemoteURL(s string) (*url.URL, bool, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return nil, false, nil
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false, nil
	}
	if err := validateImageBoxRemoteURL(u); err != nil {
		return nil, true, err
	}
	return u, true, nil
}

func validateImageBoxRemoteURL(u *url.URL) error {
	if u.User != nil {
		return fmt.Errorf("image URL must not contain credentials: %s", u.Redacted())
	}
	if u.Hostname() == "" {
		return fmt.Errorf("image URL missing host: %s", u.Redacted())
	}
	if err := rejectPrivateImageBoxHost(u.Hostname()); err != nil {
		return err
	}
	return nil
}

func rejectPrivateImageBoxHost(host string) error {
	if ip := net.ParseIP(host); ip != nil {
		return rejectPrivateImageBoxIP(host, ip)
	}
	return nil
}

func rejectPrivateImageBoxIP(host string, ip net.IP) error {
	if netutil.BlockedIP(ip) {
		return fmt.Errorf("image URL resolves to disallowed address: %s", host)
	}
	return nil
}

// Tasso PDF: il codice per scaricare le immagini da internet (client HTTP, connessione,
// redirect) è stato tolto. Tasso PDF lavora sempre offline: vedi remoteResource.
