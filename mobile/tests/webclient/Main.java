package org.example.layout;

import android.app.Activity;
import android.os.Bundle;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.LinearLayout;
import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;

public class Main extends Activity {
    static final String BASE = "https://docs.example.invalid/article/";

    static boolean cookiePresent(String header, String cookie) {
        if (header == null) return false;
        for (String pair : header.split(";")) {
            if (pair.trim().equals(cookie)) return true;
        }
        return false;
    }

    static WebResourceResponse reply(String type, String data) {
        if (type.equals("text/plain")) {
            return new WebResourceResponse(type, "UTF-8",
                    new ByteArrayInputStream(data.getBytes(StandardCharsets.UTF_8)));
        }
        // No BOM. Both the top-level document and its subresources need
        // the explicit response encoding. fetch() must preserve the bytes.
        WebResourceResponse response = new WebResourceResponse(type, null,
                new ByteArrayInputStream(data.getBytes(StandardCharsets.UTF_16LE)));
        response.setEncoding("UTF-16LE");
        return response;
    }

    static class Local extends WebViewClient {
        final String label;
        Local(String name) { label = name; }

        @Override public WebResourceResponse shouldInterceptRequest(WebView view, String url) {
            if (url.equals(BASE)) {
                return reply("text/html", "<title>文档</title><link rel=stylesheet href='css/theme'><p>Loading</p><script src='boot.js'></script>");
            }
            if (url.equals(BASE + "css/theme")) return reply("text/css", "@import 'color.css';");
            if (url.equals(BASE + "css/color.css")) return reply("text/css", "p { color: rgb(15,84,97); background:white; padding:10px }");
            if (url.equals(BASE + "boot.js")) {
                return reply("text/javascript", "document.body.dataset.owner=clientBridge.label();" +
                        "if(document.title!=='文档') throw Error('document charset');" +
                        "fetch('./omit',{credentials:'omit'}).then(async r=>{" +
                        "if(!r.ok || r.headers.has('set-cookie') || await r.text()!=='omitted') throw Error('cookie omit');" +
                        "return fetch('./data?v=1#skip',{headers:{'x-test':'ok'}});" +
                        "}).then(async r=>{" +
                        "if(r.headers.has('set-cookie')) throw Error('response cookie exposed');" +
                        "document.querySelector('p').textContent='" + label + " '+r.status+' '+r.headers.get('x-result')+' '+await r.text();" +
                        "return fetch('./cookie-check');" +
                        "}).then(async r=>document.body.dataset.cookie=await r.text()).catch(err=>document.body.dataset.cookie=err.message);");
            }
            if (url.equals(BASE + "omit")) {
                WebResourceResponse response = reply("text/plain", "omitted");
                HashMap<String,String> headers = new HashMap<>();
                headers.put("Set-Cookie", "omitted=forbidden; Path=/article/; Secure");
                response.setResponseHeaders(headers);
                return response;
            }
            if (url.equals(BASE + "cookie-check")) {
                String cookies = CookieManager.getInstance().getCookie(BASE);
                boolean ok = cookiePresent(cookies, "seed=guest") && cookiePresent(cookies, "resource=stored")
                        && !cookiePresent(cookies, "omitted=forbidden");
                return reply("text/plain", ok ? "ok" : "invalid-cookie-store");
            }
            if (url.equals(BASE + "data?v=1")) {
                WebResourceResponse result = reply("text/plain", "内容");
                result.setStatusCodeAndReasonPhrase(201, "Created");
                HashMap<String,String> headers = new HashMap<>();
                headers.put("x-result", label);
                headers.put("sEt-CoOkIe", "resource=stored; Path=/article/; Secure; HttpOnly");
                result.setResponseHeaders(headers);
                return result;
            }
            return null;
        }
    }

    static class Current extends Local {
        Current() { super("Modern"); }
        @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
            String url = request.getUrl().toString();
            if (request.isForMainFrame() != url.equals(BASE)) return null;
            String cookie = request.getRequestHeaders().get("Cookie");
            if (url.equals(BASE + "omit") && cookie != null) return reply("text/plain", "cookie was sent");
            if (url.equals(BASE + "cookie-check") && (!cookiePresent(cookie, "seed=guest") ||
                    !cookiePresent(cookie, "resource=stored") || cookiePresent(cookie, "omitted=forbidden"))) {
                return reply("text/plain", "invalid-cookie-request");
            }
            if ((request.isForMainFrame() || url.contains("data?")) && !cookiePresent(cookie, "seed=guest")) return null;
            if (url.contains("data?") && !"ok".equals(request.getRequestHeaders().get("x-test"))) return null;
            return super.shouldInterceptRequest(view, url);
        }
    }

    public static class Bridge {
        private String value = "initial";
        private final String name;
        private final WebView view;
        Bridge(String name, WebView view) { this.name = name; this.view = view; }
        @JavascriptInterface public String label() { return name; }
        @JavascriptInterface public void save(String text) {
            value = text;
            view.evaluateJavascript("({owner:document.body.dataset.owner,title:document.title,items:[1,true,null]})", result -> {
                if (("{\"owner\":\"" + name + "\",\"title\":\"文档\",\"items\":[1,true,null]}").equals(result)) {
                    view.evaluateJavascript("document.body.dataset.reply='" + name + "'", null);
                }
            });
        }
        @JavascriptInterface public String read(String unused) { return value; }
        public void hidden() { value = "hidden"; }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        CookieManager cookies = CookieManager.getInstance();
        cookies.setAcceptCookie(true);
        cookies.setCookie(BASE, "seed=guest; Path=/article/; Secure; HttpOnly");
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        WebView first = new WebView(this);
        first.addJavascriptInterface(new Bridge("Left", first), "clientBridge");
        first.setWebViewClient(new Local("Legacy"));
        Button full = new Button(this);
        full.setText("Full document");
        full.setOnClickListener(v -> {
            WebView next = new WebView(this);
            next.setWebViewClient(new Current());
            Bridge bridge = new Bridge("Attached", next);
            next.addJavascriptInterface(bridge, "removed");
            next.removeJavascriptInterface("removed");
            next.addJavascriptInterface(bridge, "clientBridge");
            setContentView(next);
            next.loadUrl(BASE);
        });
        root.addView(full, -1, 100);
        root.addView(first, -1, 300);
        WebView second = new WebView(this);
        second.addJavascriptInterface(new Bridge("Right", second), "clientBridge");
        second.setWebViewClient(new Current());
        root.addView(second, -1, 300);
        setContentView(root);
        first.loadUrl(BASE);
        second.loadUrl(BASE);
    }
}
