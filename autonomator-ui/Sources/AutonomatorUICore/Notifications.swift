import Foundation

/// One of the app's own notifications, as the core lists them
/// (`notifications list --json`; generated from the Go core's types): with
/// its source (the system's, or a routine's or hook's own) and whether it
/// waits to be acknowledged, both the core's. autonomator-ui shows the pending
/// ones, marks them delivered, lists them all in Notifications, and on a
/// click asks the core what to show (`notifications open <id>`: its link,
/// the run in its routine's window, or the app). It reads no file: only the
/// CLI.
public typealias CoreNotification = Components.Schemas.ListedNotification
