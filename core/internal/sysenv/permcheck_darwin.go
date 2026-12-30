//go:build darwin && cgo

package sysenv

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework IOKit -framework ApplicationServices -framework CoreGraphics -framework UserNotifications -framework EventKit -framework Contacts -framework AVFoundation
#import <Foundation/Foundation.h>
#import <IOKit/hidsystem/IOHIDLib.h>
#import <ApplicationServices/ApplicationServices.h>
#import <CoreGraphics/CoreGraphics.h>
#import <UserNotifications/UserNotifications.h>
#import <EventKit/EventKit.h>
#import <Contacts/Contacts.h>
#import <AVFoundation/AVFoundation.h>

enum { PA_INPUT, PA_AX, PA_SCREEN, PA_NOTIFY, PA_CALENDARS, PA_REMINDERS, PA_CONTACTS, PA_MIC, PA_CAMERA };
enum { PA_GRANTED = 0, PA_MISSING = 1, PA_UNKNOWN = 2 };
enum { PA_ASKED = 1, PA_NO_API = 0, PA_NO_BUNDLE = -1, PA_NO_USAGE = -2, PA_REFUSED = -3 };

static BOOL pa_wait(dispatch_semaphore_t s, int secs) {
	return dispatch_semaphore_wait(s, dispatch_time(DISPATCH_TIME_NOW, (int64_t)secs * NSEC_PER_SEC)) == 0;
}

static BOOL pa_in_bundle(void) {
	NSBundle *app = [NSBundle mainBundle];
	return app.bundleIdentifier != nil && [app.bundleURL.pathExtension isEqualToString:@"app"];
}

static BOOL pa_usage(NSString *key) {
	return [[NSBundle mainBundle] objectForInfoDictionaryKey:key] != nil;
}

static BOOL pa_notify_status(UNAuthorizationStatus *status) {
	dispatch_semaphore_t s = dispatch_semaphore_create(0);
	__block UNAuthorizationStatus found = UNAuthorizationStatusNotDetermined;
	[[UNUserNotificationCenter currentNotificationCenter] getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
		found = settings.authorizationStatus;
		dispatch_semaphore_signal(s);
	}];
	if (!pa_wait(s, 10)) return NO;
	*status = found;
	return YES;
}

static BOOL pa_refused(int which) {
	@autoreleasepool {
		switch (which) {
		case PA_NOTIFY: {
			UNAuthorizationStatus status;
			return pa_notify_status(&status) && status == UNAuthorizationStatusDenied;
		}
		case PA_CALENDARS: case PA_REMINDERS: {
			EKAuthorizationStatus status = [EKEventStore authorizationStatusForEntityType:which == PA_CALENDARS ? EKEntityTypeEvent : EKEntityTypeReminder];
			return status == EKAuthorizationStatusDenied || status == EKAuthorizationStatusRestricted;
		}
		case PA_CONTACTS: {
			CNAuthorizationStatus status = [CNContactStore authorizationStatusForEntityType:CNEntityTypeContacts];
			return status == CNAuthorizationStatusDenied || status == CNAuthorizationStatusRestricted;
		}
		case PA_MIC: case PA_CAMERA: {
			AVAuthorizationStatus status = [AVCaptureDevice authorizationStatusForMediaType:which == PA_MIC ? AVMediaTypeAudio : AVMediaTypeVideo];
			return status == AVAuthorizationStatusDenied || status == AVAuthorizationStatusRestricted;
		}
		}
		return NO;
	}
}

static int pa_once(int which, BOOL can, int otherwise) {
	if (!can) return otherwise;
	return pa_refused(which) ? PA_REFUSED : PA_ASKED;
}

static int pa_check(int which) {
	@autoreleasepool {
		switch (which) {
		case PA_INPUT:
			return IOHIDCheckAccess(kIOHIDRequestTypeListenEvent) == kIOHIDAccessTypeGranted ? PA_GRANTED : PA_MISSING;
		case PA_AX:
			return AXIsProcessTrusted() ? PA_GRANTED : PA_MISSING;
		case PA_SCREEN:
			return CGPreflightScreenCaptureAccess() ? PA_GRANTED : PA_MISSING;
		case PA_NOTIFY: {
			UNAuthorizationStatus status;
			if (!pa_in_bundle() || !pa_notify_status(&status)) return PA_UNKNOWN;
			return (status == UNAuthorizationStatusAuthorized || status == UNAuthorizationStatusProvisional) ? PA_GRANTED : PA_MISSING;
		}
		case PA_CALENDARS:
			return [EKEventStore authorizationStatusForEntityType:EKEntityTypeEvent] == EKAuthorizationStatusFullAccess ? PA_GRANTED : PA_MISSING;
		case PA_REMINDERS:
			return [EKEventStore authorizationStatusForEntityType:EKEntityTypeReminder] == EKAuthorizationStatusFullAccess ? PA_GRANTED : PA_MISSING;
		case PA_CONTACTS:
			return [CNContactStore authorizationStatusForEntityType:CNEntityTypeContacts] == CNAuthorizationStatusAuthorized ? PA_GRANTED : PA_MISSING;
		case PA_MIC:
			return [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio] == AVAuthorizationStatusAuthorized ? PA_GRANTED : PA_MISSING;
		case PA_CAMERA:
			return [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeVideo] == AVAuthorizationStatusAuthorized ? PA_GRANTED : PA_MISSING;
		}
		return PA_UNKNOWN;
	}
}

static int pa_can_request(int which) {
	switch (which) {
	case PA_INPUT: case PA_AX: case PA_SCREEN:
		return PA_ASKED;
	case PA_NOTIFY:
		return pa_once(which, pa_in_bundle(), PA_NO_BUNDLE);
	case PA_CALENDARS:
		return pa_once(which, pa_usage(@"NSCalendarsFullAccessUsageDescription"), PA_NO_USAGE);
	case PA_REMINDERS:
		return pa_once(which, pa_usage(@"NSRemindersFullAccessUsageDescription"), PA_NO_USAGE);
	case PA_CONTACTS:
		return pa_once(which, pa_usage(@"NSContactsUsageDescription"), PA_NO_USAGE);
	case PA_MIC:
		return pa_once(which, pa_usage(@"NSMicrophoneUsageDescription"), PA_NO_USAGE);
	case PA_CAMERA:
		return pa_once(which, pa_usage(@"NSCameraUsageDescription"), PA_NO_USAGE);
	}
	return PA_NO_API;
}

static int pa_request(int which) {
	@autoreleasepool {
		dispatch_semaphore_t s = dispatch_semaphore_create(0);
		switch (which) {
		case PA_INPUT:
			IOHIDRequestAccess(kIOHIDRequestTypeListenEvent);
			return PA_ASKED;
		case PA_AX: {
			NSDictionary *opts = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt: @YES};
			AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts);
			return PA_ASKED;
		}
		case PA_SCREEN:
			CGRequestScreenCaptureAccess();
			return PA_ASKED;
		case PA_NOTIFY: {
			[[UNUserNotificationCenter currentNotificationCenter] requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
			                                                                    completionHandler:^(BOOL ok, NSError *err) { dispatch_semaphore_signal(s); }];
			pa_wait(s, 120);
			return PA_ASKED;
		}
		case PA_CALENDARS: {
			[[EKEventStore new] requestFullAccessToEventsWithCompletion:^(BOOL ok, NSError *err) { dispatch_semaphore_signal(s); }];
			pa_wait(s, 120);
			return PA_ASKED;
		}
		case PA_REMINDERS: {
			[[EKEventStore new] requestFullAccessToRemindersWithCompletion:^(BOOL ok, NSError *err) { dispatch_semaphore_signal(s); }];
			pa_wait(s, 120);
			return PA_ASKED;
		}
		case PA_CONTACTS: {
			[[CNContactStore new] requestAccessForEntityType:CNEntityTypeContacts completionHandler:^(BOOL ok, NSError *err) { dispatch_semaphore_signal(s); }];
			pa_wait(s, 120);
			return PA_ASKED;
		}
		case PA_MIC: {
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL ok) { dispatch_semaphore_signal(s); }];
			pa_wait(s, 120);
			return PA_ASKED;
		}
		case PA_CAMERA: {
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeVideo completionHandler:^(BOOL ok) { dispatch_semaphore_signal(s); }];
			pa_wait(s, 120);
			return PA_ASKED;
		}
		}
		return PA_NO_API;
	}
}
*/
import "C"

import (
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

var checkable = map[string]C.int{
	"input-monitoring": C.PA_INPUT,
	"accessibility":    C.PA_AX,
	"screen-recording": C.PA_SCREEN,
	"notifications":    C.PA_NOTIFY,
	"calendars":        C.PA_CALENDARS,
	"reminders":        C.PA_REMINDERS,
	"contacts":         C.PA_CONTACTS,
	"microphone":       C.PA_MIC,
	"camera":           C.PA_CAMERA,
}

func CheckPermission(name string) permissions.Status {
	which, ok := checkable[name]
	switch {
	case ok:
	case permissions.Known(name):
		return permissions.Unknown
	default:
		return permissions.Unsupported
	}
	switch C.pa_check(which) {
	case C.PA_GRANTED:
		return permissions.Granted
	case C.PA_MISSING:
		return permissions.Missing
	default:
		return permissions.Unknown
	}
}

const noAPI = "macOS has no way for an app to ask for it: it's turned on in System Settings"

func CanRequestPermission(name string) (ok bool, why string) {
	which, known := checkable[name]
	if !known {
		return false, noAPI
	}
	switch C.pa_can_request(which) {
	case C.PA_ASKED:
		return true, ""
	case C.PA_NO_BUNDLE:
		return false, "only the installed app can ask: this executable isn't inside its bundle"
	case C.PA_REFUSED:
		return false, "macOS asks only once, and it wasn't allowed then"
	case C.PA_NO_USAGE:
		return false, "the app's Info.plist doesn't say why it needs it, so macOS won't ask"
	default:
		return false, noAPI
	}
}

func RequestPermission(name string) {
	if which, ok := checkable[name]; ok {
		C.pa_request(which)
	}
}
