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
enum { PA_GRANTED = 0, PA_MISSING = 1, PA_UNKNOWN = 2, PA_REFUSED = 3 };
enum { PA_ASKED = 1, PA_NO_API = 0, PA_NO_BUNDLE = -1, PA_NO_USAGE = -2, PA_CANT_ASK_AGAIN = -3 };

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

static int pa_status(BOOL granted, BOOL refused) {
	return granted ? PA_GRANTED : refused ? PA_REFUSED : PA_MISSING;
}

static int pa_notify(void) {
	if (!pa_in_bundle()) return PA_UNKNOWN;
	dispatch_semaphore_t s = dispatch_semaphore_create(0);
	__block int found = PA_UNKNOWN;
	[[UNUserNotificationCenter currentNotificationCenter] getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
		UNAuthorizationStatus is = settings.authorizationStatus;
		found = pa_status(is == UNAuthorizationStatusAuthorized || is == UNAuthorizationStatusProvisional, is == UNAuthorizationStatusDenied);
		dispatch_semaphore_signal(s);
	}];
	return pa_wait(s, 10) ? found : PA_UNKNOWN;
}

static int pa_events(EKEntityType of) {
	EKAuthorizationStatus is = [EKEventStore authorizationStatusForEntityType:of];
	return pa_status(is == EKAuthorizationStatusFullAccess, is == EKAuthorizationStatusDenied || is == EKAuthorizationStatusRestricted);
}

static int pa_contacts(void) {
	CNAuthorizationStatus is = [CNContactStore authorizationStatusForEntityType:CNEntityTypeContacts];
	return pa_status(is == CNAuthorizationStatusAuthorized, is == CNAuthorizationStatusDenied || is == CNAuthorizationStatusRestricted);
}

static int pa_capture(AVMediaType of) {
	AVAuthorizationStatus is = [AVCaptureDevice authorizationStatusForMediaType:of];
	return pa_status(is == AVAuthorizationStatusAuthorized, is == AVAuthorizationStatusDenied || is == AVAuthorizationStatusRestricted);
}

static int pa_check(int which) {
	@autoreleasepool {
		switch (which) {
		case PA_INPUT:
			return pa_status(IOHIDCheckAccess(kIOHIDRequestTypeListenEvent) == kIOHIDAccessTypeGranted, NO);
		case PA_AX:
			return pa_status(AXIsProcessTrusted(), NO);
		case PA_SCREEN:
			return pa_status(CGPreflightScreenCaptureAccess(), NO);
		case PA_NOTIFY:
			return pa_notify();
		case PA_CALENDARS:
			return pa_events(EKEntityTypeEvent);
		case PA_REMINDERS:
			return pa_events(EKEntityTypeReminder);
		case PA_CONTACTS:
			return pa_contacts();
		case PA_MIC:
			return pa_capture(AVMediaTypeAudio);
		case PA_CAMERA:
			return pa_capture(AVMediaTypeVideo);
		}
		return PA_UNKNOWN;
	}
}

static NSString *pa_usage_key(int which) {
	switch (which) {
	case PA_CALENDARS: return @"NSCalendarsFullAccessUsageDescription";
	case PA_REMINDERS: return @"NSRemindersFullAccessUsageDescription";
	case PA_CONTACTS: return @"NSContactsUsageDescription";
	case PA_MIC: return @"NSMicrophoneUsageDescription";
	case PA_CAMERA: return @"NSCameraUsageDescription";
	}
	return nil;
}

static int pa_can_request(int which) {
	NSString *key = pa_usage_key(which);
	if (which == PA_NOTIFY && !pa_in_bundle()) return PA_NO_BUNDLE;
	if (key != nil && !pa_usage(key)) return PA_NO_USAGE;
	return pa_check(which) == PA_REFUSED ? PA_CANT_ASK_AGAIN : PA_ASKED;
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
	case C.PA_MISSING, C.PA_REFUSED:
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
	case C.PA_CANT_ASK_AGAIN:
		return false, "macOS asks only once, and it isn't allowed now"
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
