package plugins

import (
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Definition struct {
	installation.File
	AccountOf    string
	PluginSource string
	Spec         mcp.ServerSpec
	Permissions  []string
	Datasets     []string
	Folder       string
	Files        map[string]string
	Stopped      said.Text
}

type Plugin struct {
	Name        string
	AccountOf   string
	Spec        mcp.ServerSpec
	Permissions []string
	Datasets    []string
	Folder      string
	Files       map[string]string
	Stopped     said.Text
}

func (d Definition) Plugin() Plugin {
	return Plugin{Name: d.Name(), AccountOf: d.AccountOf, Spec: d.Spec, Permissions: d.Permissions, Datasets: d.Datasets, Folder: d.Folder, Files: d.Files, Stopped: d.Stopped}
}

func (d Definition) HasItsOwnCommand() bool { return isRelative(d.Spec.Command) }

func (p Plugin) HasItsOwnCode() bool { return len(p.Files) > 0 }

var Fields = []programs.Field{
	{Name: "command", Type: "text", Description: "The command that starts a local server (stdio). A relative path (./server) is inside the folder; otherwise an absolute path, or a command on PATH such as python3 or npx. A plugin has either a command, a url or accountOf."},
	{Name: "args", Type: "list of text", Description: "The command's arguments."},
	{Name: "env", Type: "map of NAME: value", Description: "Its environment. A value may reference a secret as {key}, which auth login <name> asks for."},
	{Name: "dir", Type: "path", Description: "The folder the command runs in: the plugin's own, unless set."},
	{Name: "pairing", Type: "text", Description: "For a server that issues its own credential on first contact (an approval dialog, then a key shown once): what to do to approve it. auth login then starts the server first, shows this, and asks for the credential, which must be a secret its env references."},
	{Name: "url", Type: "text", Description: "A remote server's address."},
	{Name: "transport", Type: "text", Description: "How a remote server is spoken to: streamable (default), or sse for older ones."},
	{Name: "auth", Type: "text", Description: "How a remote server is signed in to: oauth (default), headers or none."},
	{Name: "headers", Type: "map of Name: value", Description: "What's sent to a remote server with each request. A value may reference a secret as {key}."},
	{Name: "scopes", Type: "list of text", Description: "The OAuth scopes to ask for."},
	{Name: "oauthClient", Type: "map", Description: "Your own OAuth app, for a server that doesn't register clients itself: clientIdKey and clientSecretKey name the secrets auth login <name> asks for, and redirectPort is the port of http://localhost:<port>/callback, which the app must allow."},
	{Name: "accountOf", Type: "text", Description: "The plugin this one is another account of: the same server, with credentials of its own. Only name and description go beside it."},
	{Name: "permissions", Type: "list of text", Description: "What the OS must allow the server before its tools can work (see Permissions below). {Titles} that use it need them too: while one isn't granted, they don't run."},
	{Name: "datasets", Type: "list of text", Description: "The datasets its tools read or write (their names, as datasets list has them), with the `datasets files` commands (see guide datasets). {Titles} that use the plugin need them too: while one can't be used, they don't run."},
	{Name: "description", Type: "text", Description: "What the server is for, shown by plugins list."},
	{Name: "name", Type: "text", Description: "Its name; when given, it must be the folder's."},
}
