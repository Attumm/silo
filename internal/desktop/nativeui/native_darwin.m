//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdlib.h>
#include <string.h>

extern void goSiloDarwinWillTerminate(void);
extern void goSiloDarwinTrayAction(int action);

static NSWindow *gSiloWindow = nil;
static WKWebView *gSiloWebView = nil;
static NSStatusItem *gSiloStatusItem = nil;
static NSMenuItem *gTrayStatusItem = nil;
static NSMenuItem *gTrayFolderItem = nil;
static NSMenuItem *gTrayPowerItem = nil;
static int gCachedRunning = 1;
static int gCachedPort = 8000;
static NSString *gCachedFolder = @"Downloads";

static NSData *gTray16Data = nil;
static NSData *gTray22Data = nil;
static NSData *gTray32Data = nil;
static NSData *gApp256Data = nil;

void siloDarwinSetIcons(
	const void *tray16, int tray16Len,
	const void *tray22, int tray22Len,
	const void *tray32, int tray32Len,
	const void *app256, int app256Len
) {
	@autoreleasepool {
		if (tray16 != NULL && tray16Len > 0) {
			gTray16Data = [NSData dataWithBytes:tray16 length:(NSUInteger)tray16Len];
		}
		if (tray22 != NULL && tray22Len > 0) {
			gTray22Data = [NSData dataWithBytes:tray22 length:(NSUInteger)tray22Len];
		}
		if (tray32 != NULL && tray32Len > 0) {
			gTray32Data = [NSData dataWithBytes:tray32 length:(NSUInteger)tray32Len];
		}
		if (app256 != NULL && app256Len > 0) {
			gApp256Data = [NSData dataWithBytes:app256 length:(NSUInteger)app256Len];
		}
	}
}

static NSImage *createSiloMenuBarIcon(void) {
	NSImage *img = [[NSImage alloc] initWithSize:NSMakeSize(18.0, 18.0)];
	if (gTray16Data != nil) {
		NSBitmapImageRep *rep16 = [NSBitmapImageRep imageRepWithData:gTray16Data];
		if (rep16 != nil) {
			[rep16 setSize:NSMakeSize(18.0, 18.0)];
			[img addRepresentation:rep16];
		}
	}
	if (gTray22Data != nil) {
		NSBitmapImageRep *rep22 = [NSBitmapImageRep imageRepWithData:gTray22Data];
		if (rep22 != nil) {
			[rep22 setSize:NSMakeSize(18.0, 18.0)];
			[img addRepresentation:rep22];
		}
	}
	if (gTray32Data != nil) {
		NSBitmapImageRep *rep32 = [NSBitmapImageRep imageRepWithData:gTray32Data];
		if (rep32 != nil) {
			[rep32 setSize:NSMakeSize(18.0, 18.0)];
			[img addRepresentation:rep32];
		}
	}
	[img setTemplate:YES];
	return img;
}

static void applyTrayMenuLabelsOnMain(void) {
	if (gTrayStatusItem != nil) {
		if (gCachedRunning) {
			[gTrayStatusItem setTitle:[NSString stringWithFormat:@"● Silo Running · Port %d", gCachedPort]];
		} else {
			[gTrayStatusItem setTitle:[NSString stringWithFormat:@"○ Silo Stopped · Port %d", gCachedPort]];
		}
	}
	if (gTrayFolderItem != nil) {
		[gTrayFolderItem setTitle:[NSString stringWithFormat:@"Folder: %@", gCachedFolder ?: @"Downloads"]];
	}
	if (gTrayPowerItem != nil) {
		[gTrayPowerItem setTitle:(gCachedRunning ? @"Stop Server" : @"Start Server")];
	}
}

@interface SiloCocoaDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate>
@property (nonatomic, copy) NSString *launchURL;
@end

@implementation SiloCocoaDelegate

- (void)showWindowAction:(id)sender {
	if (gSiloWindow != nil) {
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[gSiloWindow makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
	}
}

- (void)togglePowerAction:(id)sender {
	goSiloDarwinTrayAction(1);
}

- (void)chooseFolderAction:(id)sender {
	goSiloDarwinTrayAction(2);
}

- (void)mountDriveAction:(id)sender {
	goSiloDarwinTrayAction(3);
}

- (void)openBrowserAction:(id)sender {
	goSiloDarwinTrayAction(4);
}

- (void)reloadAction:(id)sender {
	if (gSiloWebView != nil) {
		[gSiloWebView reload];
	}
}

- (void)quitAction:(id)sender {
	[NSApp terminate:nil];
}

- (void)setupMainMenu {
	NSMenu *menubar = [[NSMenu alloc] init];

	NSMenuItem *appMenuItem = [[NSMenuItem alloc] init];
	[menubar addItem:appMenuItem];
	NSMenu *appMenu = [[NSMenu alloc] initWithTitle:@"Silo"];
	[appMenu addItemWithTitle:@"Open Silo Window" action:@selector(showWindowAction:) keyEquivalent:@"0"];
	[appMenu addItemWithTitle:@"Choose Folder…" action:@selector(chooseFolderAction:) keyEquivalent:@"o"];
	[appMenu addItem:[NSMenuItem separatorItem]];
	[appMenu addItemWithTitle:@"Hide Silo" action:@selector(hide:) keyEquivalent:@"h"];
	[appMenu addItem:[NSMenuItem separatorItem]];
	[appMenu addItemWithTitle:@"Quit Silo" action:@selector(quitAction:) keyEquivalent:@"q"];
	[appMenuItem setSubmenu:appMenu];

	NSMenuItem *editMenuItem = [[NSMenuItem alloc] init];
	[menubar addItem:editMenuItem];
	NSMenu *editMenu = [[NSMenu alloc] initWithTitle:@"Edit"];
	[editMenu addItemWithTitle:@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
	[editMenu addItemWithTitle:@"Redo" action:@selector(redo:) keyEquivalent:@"Z"];
	[editMenu addItem:[NSMenuItem separatorItem]];
	[editMenu addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
	[editMenu addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
	[editMenu addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
	[editMenu addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
	[editMenuItem setSubmenu:editMenu];

	NSMenuItem *winMenuItem = [[NSMenuItem alloc] init];
	[menubar addItem:winMenuItem];
	NSMenu *winMenu = [[NSMenu alloc] initWithTitle:@"Window"];
	[winMenu addItemWithTitle:@"Reload Workspace" action:@selector(reloadAction:) keyEquivalent:@"r"];
	[winMenu addItemWithTitle:@"Minimize" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
	[winMenu addItemWithTitle:@"Close to Menu Bar" action:@selector(performClose:) keyEquivalent:@"w"];
	[winMenuItem setSubmenu:winMenu];

	[NSApp setMainMenu:menubar];
}

- (void)setupStatusBarItem {
	gSiloStatusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
	if (gSiloStatusItem.button != nil) {
		gSiloStatusItem.button.image = createSiloMenuBarIcon();
		gSiloStatusItem.button.toolTip = @"Silo File & Media Server";
	}
	NSMenu *trayMenu = [[NSMenu alloc] initWithTitle:@"Silo"];

	gTrayStatusItem = [[NSMenuItem alloc] initWithTitle:@"● Silo Running" action:nil keyEquivalent:@""];
	[gTrayStatusItem setEnabled:NO];
	[trayMenu addItem:gTrayStatusItem];

	gTrayFolderItem = [[NSMenuItem alloc] initWithTitle:@"Folder: Downloads" action:nil keyEquivalent:@""];
	[gTrayFolderItem setEnabled:NO];
	[trayMenu addItem:gTrayFolderItem];

	[trayMenu addItem:[NSMenuItem separatorItem]];

	NSMenuItem *openItem = [[NSMenuItem alloc] initWithTitle:@"Open Silo Window" action:@selector(showWindowAction:) keyEquivalent:@""];
	[openItem setTarget:self];
	[trayMenu addItem:openItem];

	NSMenuItem *folderItem = [[NSMenuItem alloc] initWithTitle:@"Choose Folder…" action:@selector(chooseFolderAction:) keyEquivalent:@""];
	[folderItem setTarget:self];
	[trayMenu addItem:folderItem];

	gTrayPowerItem = [[NSMenuItem alloc] initWithTitle:@"Stop Server" action:@selector(togglePowerAction:) keyEquivalent:@""];
	[gTrayPowerItem setTarget:self];
	[trayMenu addItem:gTrayPowerItem];

	NSMenuItem *mountItem = [[NSMenuItem alloc] initWithTitle:@"Mount in Finder (WebDAV)" action:@selector(mountDriveAction:) keyEquivalent:@""];
	[mountItem setTarget:self];
	[trayMenu addItem:mountItem];

	NSMenuItem *browserItem = [[NSMenuItem alloc] initWithTitle:@"Open Web UI in Browser" action:@selector(openBrowserAction:) keyEquivalent:@""];
	[browserItem setTarget:self];
	[trayMenu addItem:browserItem];

	[trayMenu addItem:[NSMenuItem separatorItem]];

	NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"Quit Silo" action:@selector(quitAction:) keyEquivalent:@"q"];
	[quitItem setTarget:self];
	[trayMenu addItem:quitItem];

	gSiloStatusItem.menu = trayMenu;
	applyTrayMenuLabelsOnMain();
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
	if ([[NSBundle mainBundle] objectForInfoDictionaryKey:@"CFBundleIconFile"] == nil && gApp256Data != nil) {
		NSImage *dockIcon = [[NSImage alloc] initWithData:gApp256Data];
		if (dockIcon != nil) {
			[NSApp setApplicationIconImage:dockIcon];
		}
	}

	[self setupMainMenu];
	[self setupStatusBarItem];

	NSRect frame = NSMakeRect(0, 0, 1280, 960);
	NSUInteger style = NSWindowStyleMaskTitled |
	                   NSWindowStyleMaskClosable |
	                   NSWindowStyleMaskMiniaturizable |
	                   NSWindowStyleMaskResizable;

	gSiloWindow = [[NSWindow alloc] initWithContentRect:frame
	                                          styleMask:style
	                                            backing:NSBackingStoreBuffered
	                                              defer:NO];
	[gSiloWindow setTitle:@"Silo"];
	[gSiloWindow setContentMinSize:NSMakeSize(1024, 760)];
	[gSiloWindow setMinSize:NSMakeSize(1024, 760)];
	[gSiloWindow center];
	[gSiloWindow setDelegate:self];
	[gSiloWindow setReleasedWhenClosed:NO];

	WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
	gSiloWebView = [[WKWebView alloc] initWithFrame:[[gSiloWindow contentView] bounds] configuration:cfg];
	[gSiloWebView setAutoresizingMask:(NSViewWidthSizable | NSViewHeightSizable)];
	[gSiloWebView setUIDelegate:self];
	[gSiloWebView setNavigationDelegate:self];

	[[gSiloWindow contentView] addSubview:gSiloWebView];

	NSURL *url = [NSURL URLWithString:self.launchURL];
	if (url != nil) {
		[gSiloWebView loadRequest:[NSURLRequest requestWithURL:url]];
	}

	const char *bgEnv = getenv("SILO_DESKTOP_BACKGROUND");
	if (bgEnv != NULL && strcmp(bgEnv, "1") == 0) {
		[gSiloWindow orderBack:nil];
	} else {
		[gSiloWindow makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
	}
}

// Closing the window keeps Silo running quietly in the macOS Menu Bar tray.
- (BOOL)windowShouldClose:(NSWindow *)sender {
	[sender orderOut:nil];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
	return NO;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)theApplication hasVisibleWindows:(BOOL)flag {
	[self showWindowAction:nil];
	return YES;
}

- (void)applicationWillTerminate:(NSNotification *)notification {
	goSiloDarwinWillTerminate();
}

- (WKWebView *)webView:(WKWebView *)webView
createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
   forNavigationAction:(WKNavigationAction *)navigationAction
        windowFeatures:(WKWindowFeatures *)windowFeatures {
	if (navigationAction.targetFrame == nil && navigationAction.request.URL != nil) {
		[[NSWorkspace sharedWorkspace] openURL:navigationAction.request.URL];
	}
	return nil;
}

- (void)webView:(WKWebView *)webView
runJavaScriptAlertPanelWithMessage:(NSString *)message
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(void))completionHandler {
	NSAlert *alert = [[NSAlert alloc] init];
	[alert setMessageText:@"Silo"];
	[alert setInformativeText:message ?: @""];
	[alert addButtonWithTitle:@"OK"];
	if (gSiloWindow != nil && [gSiloWindow isVisible]) {
		[alert beginSheetModalForWindow:gSiloWindow completionHandler:^(NSModalResponse returnCode) {
			completionHandler();
		}];
	} else {
		[alert runModal];
		completionHandler();
	}
}

- (void)webView:(WKWebView *)webView
runJavaScriptConfirmPanelWithMessage:(NSString *)message
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(BOOL result))completionHandler {
	NSAlert *alert = [[NSAlert alloc] init];
	[alert setMessageText:@"Silo"];
	[alert setInformativeText:message ?: @""];
	[alert addButtonWithTitle:@"OK"];
	[alert addButtonWithTitle:@"Cancel"];
	if (gSiloWindow != nil && [gSiloWindow isVisible]) {
		[alert beginSheetModalForWindow:gSiloWindow completionHandler:^(NSModalResponse returnCode) {
			completionHandler(returnCode == NSAlertFirstButtonReturn);
		}];
	} else {
		NSModalResponse resp = [alert runModal];
		completionHandler(resp == NSAlertFirstButtonReturn);
	}
}

- (void)webView:(WKWebView *)webView
runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(NSArray<NSURL *> *URLs))completionHandler {
	NSOpenPanel *panel = [NSOpenPanel openPanel];
	[panel setCanChooseFiles:YES];
	[panel setCanChooseDirectories:[parameters allowsDirectories]];
	[panel setAllowsMultipleSelection:[parameters allowsMultipleSelection]];
	if (gSiloWindow != nil && [gSiloWindow isVisible]) {
		[panel beginSheetModalForWindow:gSiloWindow completionHandler:^(NSModalResponse result) {
			if (result == NSModalResponseOK) {
				completionHandler([panel URLs]);
			} else {
				completionHandler(nil);
			}
		}];
	} else {
		NSModalResponse result = [panel runModal];
		completionHandler(result == NSModalResponseOK ? [panel URLs] : nil);
	}
}

@end

void siloDarwinRunApp(const char *cURL) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		const char *bgEnv = getenv("SILO_DESKTOP_BACKGROUND");
		if (bgEnv != NULL && strcmp(bgEnv, "1") == 0) {
			[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		} else {
			[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		}

		SiloCocoaDelegate *del = [[SiloCocoaDelegate alloc] init];
		del.launchURL = [NSString stringWithUTF8String:cURL];
		[NSApp setDelegate:del];
		[NSApp run];
	}
}

void siloDarwinFocusWindow(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gSiloWindow != nil) {
			[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
			[gSiloWindow makeKeyAndOrderFront:nil];
			[NSApp activateIgnoringOtherApps:YES];
		}
	});
}

void siloDarwinQuitApp(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSApp terminate:nil];
	});
}

void siloDarwinUpdateTray(int running, int port, const char *cFolder) {
	NSString *folderCopy = cFolder ? [NSString stringWithUTF8String:cFolder] : @"Downloads";
	dispatch_async(dispatch_get_main_queue(), ^{
		gCachedRunning = running;
		gCachedPort = port;
		gCachedFolder = folderCopy;
		applyTrayMenuLabelsOnMain();
	});
}

char *siloDarwinPickFolder(const char *cInitialDir, int *outCancelled) {
	__block char *result = NULL;
	__block int cancelled = 1;
	NSString *initPath = cInitialDir ? [NSString stringWithUTF8String:cInitialDir] : nil;

	void (^presentBlock)(void) = ^{
		NSOpenPanel *panel = [NSOpenPanel openPanel];
		[panel setTitle:@"Choose Folder to Share with Silo"];
		[panel setMessage:@"Select any folder on your Mac to serve with Silo:"];
		[panel setPrompt:@"Share Folder"];
		[panel setCanChooseDirectories:YES];
		[panel setCanChooseFiles:NO];
		[panel setCanCreateDirectories:YES];
		[panel setAllowsMultipleSelection:NO];
		if (initPath != nil && [initPath length] > 0) {
			BOOL isDir = NO;
			if ([[NSFileManager defaultManager] fileExistsAtPath:initPath isDirectory:&isDir] && isDir) {
				[panel setDirectoryURL:[NSURL fileURLWithPath:initPath isDirectory:YES]];
			}
		}
		[NSApp activateIgnoringOtherApps:YES];
		NSModalResponse resp = [panel runModal];
		if (resp == NSModalResponseOK && panel.URL != nil) {
			const char *utf8 = [[panel.URL path] UTF8String];
			if (utf8 != NULL) {
				result = strdup(utf8);
				cancelled = 0;
			}
		}
	};

	if ([NSThread isMainThread]) {
		presentBlock();
	} else {
		dispatch_sync(dispatch_get_main_queue(), presentBlock);
	}
	*outCancelled = cancelled;
	return result;
}
