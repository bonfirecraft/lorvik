package cli

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/cli/cmdutil"
)

func newAttach(a *app) *cobra.Command {
	var (
		list   bool
		getID  string
		rmID   string
		outDir string
	)
	cmd := &cobra.Command{
		Use:   "attach <card> [file]",
		Short: "Attach, list, download or remove images on a card",
		Long: `Attach a PNG, JPEG, WebP or GIF image (up to 5 MiB) to a card, or manage
existing attachments.

Examples:
  lorvik attach 42 screenshot.png
  lorvik attach 42 --list
  lorvik attach 42 --get 106666050296328901 -o /tmp/shot.png
  lorvik attach 42 --rm 106666050296328901`,
		Args: usageArgs(cobra.RangeArgs(1, 2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := parseNum(args[0])
			if err != nil {
				return err
			}
			c, slug, err := a.api()
			if err != nil {
				return err
			}
			ctx := cmd.Context()

			switch {
			case list:
				card, err := c.GetCard(ctx, slug, n)
				if err != nil {
					return err
				}
				atts := card.Attachments
				if atts == nil {
					atts = []apitypes.Attachment{}
				}
				return a.emit(atts, func(p *cmdutil.Printer) {
					if len(atts) == 0 {
						p.Line("no attachments on #%d", n)
						return
					}
					for _, att := range atts {
						p.Line("%s  %s  %s  (%d B)", att.ID, att.FileName, att.MimeType, att.ByteSize)
					}
				})

			case rmID != "":
				if err := c.DeleteAttachment(ctx, slug, n, rmID); err != nil {
					return err
				}
				return a.emit(map[string]any{"card": n, "id": rmID, "deleted": true}, func(p *cmdutil.Printer) {
					p.Line("removed attachment %s from #%d", rmID, n)
				})

			case getID != "":
				data, ct, err := c.GetAttachment(ctx, slug, n, getID)
				if err != nil {
					return err
				}
				dest := outDir
				if dest == "" {
					card, gerr := c.GetCard(ctx, slug, n)
					if gerr == nil {
						for _, att := range card.Attachments {
							if att.ID == getID {
								base := filepath.Base(att.FileName)
								if base != "" && base != "." && base != ".." && base != string(filepath.Separator) {
									dest = base
								}
								break
							}
						}
					}
					if dest == "" {
						dest = getID + ".bin"
					}
				}
				if err := os.WriteFile(dest, data, 0o600); err != nil {
					return fmt.Errorf("write %s: %w", dest, err)
				}
				return a.emit(map[string]any{"card": n, "id": getID, "path": dest, "mime_type": ct, "bytes": len(data)}, func(p *cmdutil.Printer) {
					p.Line("saved %s (%d B, %s)", dest, len(data), ct)
				})

			default:
				if len(args) < 2 {
					return cmdutil.Usagef("pass an image file path, or one of --list, --get, --rm")
				}
				filePath := args[1]
				raw, err := os.ReadFile(filePath)
				if err != nil {
					return fmt.Errorf("read %s: %w", filePath, err)
				}
				att, err := c.CreateAttachment(ctx, slug, n, apitypes.CreateAttachment{
					FileName:   filepath.Base(filePath),
					DataBase64: base64.StdEncoding.EncodeToString(raw),
				})
				if err != nil {
					return err
				}
				return a.emit(att, func(p *cmdutil.Printer) {
					p.Line("attached %s (%s, %d B) to #%d  id=%s", att.FileName, att.MimeType, att.ByteSize, n, att.ID)
				})
			}
		},
	}
	f := cmd.Flags()
	f.BoolVar(&list, "list", false, "List attachments on the card")
	f.StringVar(&getID, "get", "", "Download attachment by id")
	f.StringVar(&rmID, "rm", "", "Delete attachment by id")
	f.StringVarP(&outDir, "out", "o", "", "Output file path for --get")
	return cmd
}
