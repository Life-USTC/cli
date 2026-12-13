package upload

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	coreserver "github.com/Life-USTC/client-core/server"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdUpload() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload [command]",
		Short: "Manage file uploads",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUploadList(cmd)
		},
	}
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdFile())
	cmd.AddCommand(newCmdRename())
	cmd.AddCommand(newCmdDelete())
	cmd.AddCommand(newCmdDownload())
	return cmd
}

func runUploadList(cmd *cobra.Command) error {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	data, err := fetchAllUploads(cmd.Context(), c)
	if err != nil {
		return err
	}
	list := cmdutil.NewListResult(data, "data").FinalizeServerSide(0)

	if !output.IsJSON() {
		m := cmdutil.AsMap(data)
		if m != nil {
			used, _ := cmdutil.AsMap(m["meta"])["usedBytes"].(float64)
			quota, _ := cmdutil.AsMap(m["meta"])["quotaBytes"].(float64)
			if quota > 0 {
				output.Dim(fmt.Sprintf("  Usage: %s / %s", humanSize(int64(used)), humanSize(int64(quota))))
			}
		}
	}

	return output.OutputList(list.Raw, list.Rows, []output.Column{
		{Header: "ID", Key: "id"},
		{Header: "Filename", Key: "filename"},
		{Header: "Size", Key: "size"},
	}, list.Total, list.Page)
}

func newCmdList() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your uploads",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUploadList(cmd)
		},
	}
}

func newCmdFile() *cobra.Command {
	var contentType string
	cmd := &cobra.Command{
		Use:   "create <filepath>",
		Short: "Upload a file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			filePath := args[0]
			f, err := os.Open(filePath)
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()

			stat, err := f.Stat()
			if err != nil {
				return err
			}

			if contentType == "" {
				contentType = guessContentType(filePath)
			}

			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}

			filename := filepath.Base(filePath)
			result, err := coreserver.UploadFile(cmd.Context(), c, coreserver.UploadInput{
				Filename:    filename,
				ContentType: contentType,
				Size:        stat.Size(),
				Body:        f,
			})
			if err != nil {
				return err
			}

			output.Success(fmt.Sprintf("Uploaded %s (key: %s)", filename, result.Key))
			return nil
		},
	}
	cmd.Flags().StringVar(&contentType, "content-type", "", "Content type")
	return cmd
}

// The server trims IDs and filenames using JavaScript String.trim().
func trimUploadField(value string) string {
	return strings.TrimFunc(value, func(r rune) bool {
		return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r)
	})
}

func newCmdRename() *cobra.Command {
	var filename string
	cmd := &cobra.Command{
		Use:     "rename <upload-id>",
		Aliases: []string{"mv"},
		Short:   "Rename an upload",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := trimUploadField(args[0])
			if id == "" {
				return fmt.Errorf("upload ID cannot be blank")
			}
			for _, r := range filename {
				if r < 32 || r == 127 {
					return fmt.Errorf("--filename cannot contain ASCII control characters")
				}
			}
			name := trimUploadField(filename)
			if name == "" {
				return fmt.Errorf("--filename cannot be blank")
			}
			if cmdutil.UTF16Length(name) > 255 {
				return fmt.Errorf("--filename must be at most 255 UTF-16 code units after trimming")
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			saved, err := api.ReadTypedResponse[openapi.UploadRenameResponseSchema](c.UpdateUpload(cmd.Context(), id, openapi.UpdateUploadJSONRequestBody{Filename: name}))
			const check = "Run 'life-ustc workspace upload list' on the same server before retrying"
			if err != nil {
				status, rejected := errors.AsType[*api.ResponseStatusError](err)
				if rejected && status.StatusCode < http.StatusInternalServerError && status.StatusCode != http.StatusRequestTimeout {
					return err
				}
				return fmt.Errorf("could not confirm the rename (%w). %s", err, check)
			}
			if saved.Upload.Id != id || saved.Upload.Filename != name {
				return fmt.Errorf("the server did not confirm this upload and filename. %s", check)
			}
			return cmdutil.WriteResult(saved, "Upload renamed.")
		},
	}
	cmd.Flags().StringVar(&filename, "filename", "", "New filename (required)")
	_ = cmd.MarkFlagRequired("filename")
	return cmd
}

func newCmdDelete() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete [upload-id]",
		Aliases: []string{"rm"},
		Short:   "Delete an upload",
		Long:    "Delete an upload. When run interactively without an ID, shows your uploads and lets you pick one. Scripts must supply an ID and --yes.",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			var row map[string]any
			if len(args) == 1 {
				id = strings.TrimSpace(args[0])
				if id == "" {
					return fmt.Errorf("upload ID cannot be blank")
				}
			}
			if id == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("upload id is required in non-interactive mode")
				}
				picked, err := promptUploadPick(cmd, "Pick an upload to delete")
				if err != nil {
					return err
				}
				if picked == nil {
					return nil
				}
				id, _ = picked["id"].(string)
				row = picked
			} else {
				row = map[string]any{"id": id}
			}
			if strings.TrimSpace(id) == "" {
				return fmt.Errorf("missing ID for selected upload")
			}
			label := uploadLabelFromRow(row)
			confirmed, err := cmdutil.ConfirmDelete(label, yes)
			if err != nil || !confirmed {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.UploadDeleteResponseSchema](c.DeleteUpload(cmd.Context(), id))
			if err != nil {
				return err
			}
			if cmdutil.AsMap(data)["deletedId"] != id {
				return fmt.Errorf("the server did not confirm this deletion. Check your uploads before retrying")
			}
			return cmdutil.WriteResult(data, "Upload deleted.")
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation (required for scripts)")
	return cmd
}

func newCmdDownload() *cobra.Command {
	var download cmdutil.DownloadOptions
	cmd := &cobra.Command{
		Use:     "download <upload-id>",
		Aliases: []string{"dl"},
		Short:   "Download a file",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := strings.TrimSpace(args[0])
			if id == "" {
				return fmt.Errorf("upload ID cannot be blank")
			}
			if err := download.Validate(cmd); err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			resp, err := c.DownloadUpload(cmd.Context(), id)
			if err != nil {
				return err
			}
			return download.Save(resp, nil)
		},
	}
	download.AddFlags(cmd)
	return cmd
}

// promptUploadPick loads the user's uploads and lets them pick one.
func promptUploadPick(cmd *cobra.Command, prompt string) (map[string]any, error) {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return nil, err
	}
	data, err := fetchAllUploads(cmd.Context(), c)
	if err != nil {
		return nil, err
	}
	_, rows, _, _ := cmdutil.ExtractList(data, "data")
	if len(rows) == 0 {
		output.Dim("  No uploads found.")
		return nil, nil
	}
	return cmdutil.PromptPick(rows, []output.Column{
		{Header: "Filename", Key: "filename"},
		{Header: "Size", Key: "size"},
		{Header: "ID", Key: "id"},
	}, "id", prompt)
}

// uploadLabelFromRow returns a short summary for confirm messages.
func uploadLabelFromRow(row map[string]any) string {
	if row == nil {
		return "this upload"
	}
	filename, _ := row["filename"].(string)
	if filename != "" {
		return filename
	}
	id, _ := row["id"].(string)
	if id != "" {
		return "upload " + id
	}
	return "this upload"
}

func humanSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func guessContentType(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".txt":
		return "text/plain"
	case ".md":
		return "text/markdown"
	case ".zip":
		return "application/zip"
	default:
		return "application/octet-stream"
	}
}

func fetchAllUploads(ctx context.Context, client *api.TypedClient) (any, error) {
	return youngutil.FetchAllPages(ctx, func(ctx context.Context, query url.Values) (any, error) {
		page, err := cmdutil.Int64PtrIfSet(query.Get("page"))
		if err != nil {
			return nil, err
		}
		pageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
		if err != nil {
			return nil, err
		}
		return api.ParseResponse[openapi.UploadsListResponseSchema](client.ListUploads(ctx, &openapi.ListUploadsParams{Page: page, PageSize: pageSize}))
	}, "/api/workspace/uploads", url.Values{}, "data", 100, "id")
}
