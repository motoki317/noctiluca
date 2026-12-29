package discord

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/motoki317/noctiluca/pkg/util/newfile"
)

func (a *adapter) file(ctx context.Context, ref string) (*sdk.Attachment, error) {
	parts := strings.Split(ref, ":")
	if len(parts) != 4 || parts[0] != a.name {
		return nil, errors.New("invalid Discord file reference")
	}
	channel, err := parseID(parts[1])
	if err != nil {
		return nil, err
	}
	message, err := parseID(parts[2])
	if err != nil {
		return nil, err
	}
	id, err := parseID(parts[3])
	if err != nil {
		return nil, err
	}
	m, err := a.api.GetMessage(channel, message, rest.WithCtx(ctx))
	if err != nil {
		return nil, discordError("read Discord attachment failed", err)
	}
	for _, file := range m.Attachments {
		if file.ID == id {
			if !cdnURL(file.URL) {
				return nil, errors.New("attachment has no Discord CDN URL")
			}
			return &file, nil
		}
	}
	return nil, errors.New("attachment not found in Discord message")
}

func cdnURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && (u.Host == "cdn.discordapp.com" || u.Host == "media.discordapp.net")
}

func (a *adapter) download(ctx context.Context, in toolInput) (any, error) {
	file, err := a.file(ctx, in.FileRef)
	if err != nil {
		return nil, err
	}
	err = newfile.Write(in.Path, func(out io.Writer) error {
		return a.downloadAttachment(ctx, file.URL, out)
	})
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": in.Path, "file_ref": in.FileRef}, nil
}

func (a *adapter) downloadAttachment(ctx context.Context, url string, out io.Writer) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errors.New("invalid Discord attachment URL")
	}
	client := *a.files.HTTPClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || !cdnURL(req.URL.String()) {
			return errors.New("invalid Discord attachment redirect")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return discordError("download Discord attachment failed", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("download Discord attachment failed")
	}
	if _, err = io.Copy(out, response.Body); err != nil {
		return errors.New("read Discord attachment bytes failed")
	}
	return nil
}
