package httpapi

import (
 "context"
 "errors"
 "io"
 "net"
 "net/http"
 "net/netip"
 "net/url"
 "strings"
 "time"
)

var errCaptureAddress = errors.New("address not allowed")

func publicIP(ip netip.Addr) bool {
 ip = ip.Unmap()
 return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && !netip.MustParsePrefix("198.18.0.0/15").Contains(ip) && !netip.MustParsePrefix("192.0.0.0/24").Contains(ip) && !netip.MustParsePrefix("192.0.2.0/24").Contains(ip) && !netip.MustParsePrefix("198.51.100.0/24").Contains(ip) && !netip.MustParsePrefix("203.0.113.0/24").Contains(ip) && !netip.MustParsePrefix("2001:db8::/32").Contains(ip) && !netip.MustParsePrefix("64:ff9b::/96").Contains(ip) && !netip.MustParsePrefix("2002::/16").Contains(ip)
}

func validCaptureURL(u *url.URL) bool {
 return u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && (u.Port() == "" || (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443"))
}

func (s *Server) fetchWebPage(w http.ResponseWriter, r *http.Request) {
 var input struct { URL string `json:"url"` }
 if !decodeJSON(w,r,&input) { return }
 u, err := url.Parse(strings.TrimSpace(input.URL))
 if err != nil || !validCaptureURL(u) { writeError(w,400,"invalid_url","Informe uma URL HTTP ou HTTPS válida"); return }
 transport := &http.Transport{DisableKeepAlives:true, TLSHandshakeTimeout:8*time.Second, ResponseHeaderTimeout:10*time.Second}
 transport.DialContext = func(ctx context.Context, network, address string) (net.Conn,error) {
  host,port,err := net.SplitHostPort(address); if err != nil { return nil,err }
  ips,err := net.DefaultResolver.LookupNetIP(ctx,"ip",host); if err != nil { return nil,err }
  for _,ip := range ips { if !publicIP(ip) { return nil, &net.OpError{Op:"dial",Net:network,Err:errCaptureAddress} } }
  var last error
  for _,ip := range ips { c,e := (&net.Dialer{Timeout:5*time.Second}).DialContext(ctx,network,net.JoinHostPort(ip.String(),port)); if e == nil { return c,nil }; last=e }
  if last == nil { last=errCaptureAddress }; return nil,last
 }
 defer transport.CloseIdleConnections()
 client := &http.Client{Transport:transport,Timeout:20*time.Second,CheckRedirect:func(req *http.Request, via []*http.Request) error {
  if len(via)>=5 || !validCaptureURL(req.URL) { return errCaptureAddress }; return nil
 }}
 req,err := http.NewRequestWithContext(r.Context(),"GET",u.String(),nil)
 if err != nil { writeError(w,400,"invalid_url","URL inválida"); return }
 req.Header.Set("User-Agent","NotesCore/1.0 web capture")
 req.Header.Set("Accept","text/html,application/xhtml+xml")
 resp,err := client.Do(req)
 if err != nil { writeError(w,502,"capture_failed","Não foi possível acessar a página pública"); return }
 defer resp.Body.Close()
 if resp.StatusCode < 200 || resp.StatusCode >= 300 { writeError(w,502,"capture_failed","O site recusou a captura"); return }
 ct := strings.ToLower(resp.Header.Get("Content-Type"))
 if !strings.Contains(ct,"text/html") && !strings.Contains(ct,"application/xhtml+xml") { writeError(w,415,"unsupported_content","A captura aceita páginas HTML"); return }
 body,err := io.ReadAll(io.LimitReader(resp.Body,(10<<20)+1))
 if err != nil || len(body)>10<<20 { writeError(w,413,"capture_too_large","Página indisponível ou maior que 10 MiB"); return }
 writeJSON(w,200,map[string]string{"html":string(body),"url":resp.Request.URL.String()})
}
