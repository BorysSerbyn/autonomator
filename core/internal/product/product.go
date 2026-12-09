package product

var (
	Name         = "Autonomator"
	Command      = "autono"
	Folder       = "autonomator"
	BundlePrefix = "dev"
)

func BundleID() string { return BundlePrefix + "." + Command }

func KeychainService() string { return BundleID() }

var Version = "0.0.0-dev"

var SourceDir = ""

var TemplatesDir = ""

var (
	ReleaseRepo    = "BorysSerbyn/autonomator"
	PublicReleases = true
	ReleaseWeb     = "https://github.com"
	ReleaseAPI     = "https://api.github.com"
)

var BugReports = ""

var TeamID = ""
