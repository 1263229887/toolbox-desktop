package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation -framework CFNetwork
#import <Foundation/Foundation.h>
#import <CFNetwork/CFNetwork.h>

// 每次按目标地址查询，跟随系统代理开关和例外列表。只处理静态代理。
static char *proxyForURL(const char *target) {
	@autoreleasepool {
		NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:target]];
		CFDictionaryRef settings = CFNetworkCopySystemProxySettings();
		if (!settings || !url) {
			if (settings) CFRelease(settings);
			return NULL;
		}
		NSArray *list = [(NSArray *)CFNetworkCopyProxiesForURL((CFURLRef)url, settings) autorelease];
		CFRelease(settings);
		NSDictionary *proxy = list.firstObject;
		NSString *type = proxy[(NSString *)kCFProxyTypeKey];
		NSString *host = proxy[(NSString *)kCFProxyHostNameKey];
		NSNumber *port = proxy[(NSString *)kCFProxyPortNumberKey];
		if (!host || !port) return NULL;
		NSURLComponents *parts = [NSURLComponents new];
		if ([type isEqual:(NSString *)kCFProxyTypeSOCKS]) parts.scheme = @"socks5";
		else if ([type isEqual:(NSString *)kCFProxyTypeHTTP] || [type isEqual:(NSString *)kCFProxyTypeHTTPS]) parts.scheme = @"http";
		parts.host = host;
		parts.port = port;
		char *result = parts.scheme && parts.string ? strdup(parts.string.UTF8String) : NULL;
		[parts release];
		return result;
	}
}
*/
import "C"

import (
	"net/http"
	"net/url"
	"unsafe"
)

func xSystemProxy(req *http.Request) (*url.URL, error) {
	target := C.CString(req.URL.Scheme + "://" + req.URL.Host)
	defer C.free(unsafe.Pointer(target))
	proxy := C.proxyForURL(target)
	if proxy == nil {
		return http.ProxyFromEnvironment(req)
	}
	defer C.free(unsafe.Pointer(proxy))
	return url.Parse(C.GoString(proxy))
}
