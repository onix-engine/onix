import { webview } from '@kit.ArkWeb';

// Serve the packaged site from one origin so fetch and WebAssembly streaming
// work offline without granting file URLs cross-origin access.
const origin = 'https://onix.invalid/';

function contentType(path: string): string {
  switch (path) {
    case 'index.html':
      return 'text/html';
    case 'runtime/wasm_exec.js':
      return 'application/javascript';
    case 'resources/main.wasm':
      return 'application/wasm';
    case 'resources/catalog.bin':
      return 'application/octet-stream';
    case 'manifest.webmanifest':
      return 'application/manifest+json';
    case 'icon.svg':
      return 'image/svg+xml';
    case 'launch_logo.png':
    case 'launch_background.png':
    case 'favicon.png':
    case 'apple-touch-icon.png':
    case 'icon-192.png':
    case 'icon-512.png':
      return 'image/png';
    default:
      return /^resources\/[a-z0-9_-]+\.dat$/.test(path) ? 'application/octet-stream' : '';
  }
}

@Entry
@Component
struct Index {
  private controller: webview.WebviewController = new webview.WebviewController();

  build() {
    Stack() {
      Web({ src: origin + 'index.html', controller: this.controller })
        .width('100%')
        .height('100%')
        .javaScriptAccess(true)
        .domStorageAccess(true)
        .fileAccess(false)
        .onInterceptRequest((event) => {
          if (!event) {
            return null;
          }
          const url = event.request.getRequestUrl();
          if (!url.startsWith(origin)) {
            return null;
          }
          const path = url.substring(origin.length);
          const mime = contentType(path);
          if (!mime) {
            return null;
          }
          const response = new WebResourceResponse();
          response.setResponseData($rawfile(path));
          response.setResponseMimeType(mime);
          response.setResponseEncoding('utf-8');
          response.setResponseCode(200);
          response.setReasonMessage('OK');
          return response;
        })
    }
  }
}
