//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#include "_cgo_export.h"

@interface Menubar : NSObject <NSApplicationDelegate>
@property(strong) NSStatusItem *item;
@property BOOL terminating;
@end

@implementation Menubar
- (void)applicationDidFinishLaunching:(NSNotification *)note {
	self.item = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
	NSImage *icon = [[NSImage imageNamed:NSImageNameApplicationIcon] copy];
	icon.size = NSMakeSize(18, 18);
	self.item.button.image = icon;
	self.item.button.toolTip = @"DiscSelector";
	NSMenu *menu = [NSMenu new];
	[menu addItemWithTitle:@"Open DiscSelector" action:@selector(open:) keyEquivalent:@""].target = self;
	[menu addItem:NSMenuItem.separatorItem];
	[menu addItemWithTitle:@"Quit" action:@selector(quit:) keyEquivalent:@"q"].target = self;
	self.item.menu = menu;
}
- (void)open:(id)sender { menubarOpen(); }
- (void)quit:(id)sender { menubarQuit(); }
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
	menubarOpen();
	return NO;
}
// Logging out, for one. Answer later, when the catalog is closed.
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)app {
	self.terminating = YES;
	menubarQuit();
	return NSTerminateLater;
}
@end

static Menubar *menubar;

void menubarRun(void) {
	@autoreleasepool {
		menubar = [Menubar new];
		NSApplication.sharedApplication.delegate = menubar;
		[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		[NSApp run];
	}
}

void menubarStop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (menubar.terminating) {
			[NSApp replyToApplicationShouldTerminate:YES];
			return;
		}
		[NSApp stop:nil];
		// stop only takes effect after the next event, so make one.
		[NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint
			modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:YES];
	});
}
