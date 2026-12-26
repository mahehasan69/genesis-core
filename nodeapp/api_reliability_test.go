package nodeapp
import("net/http";"net/http/httptest";"testing")
func TestHealthEndpointMethodAndResponseContract(t *testing.T){
 handler:=NewAPIServer(&Runtime{}).handler()
 get:=httptest.NewRecorder();handler.ServeHTTP(get,httptest.NewRequest(http.MethodGet,"/health",nil))
 if get.Code!=http.StatusOK{t.Fatalf("GET health status %d",get.Code)}
 if get.Header().Get("Content-Type")!="application/json"{t.Fatalf("content type %q",get.Header().Get("Content-Type"))}
 post:=httptest.NewRecorder();handler.ServeHTTP(post,httptest.NewRequest(http.MethodPost,"/health",nil))
 if post.Code!=http.StatusMethodNotAllowed{t.Fatalf("POST health status %d",post.Code)}
}
func TestUnknownAPIPathReturnsNotFound(t *testing.T){
 recorder:=httptest.NewRecorder();NewAPIServer(&Runtime{}).handler().ServeHTTP(recorder,httptest.NewRequest(http.MethodGet,"/not-a-real-endpoint",nil))
 if recorder.Code!=http.StatusNotFound{t.Fatalf("unknown route status %d",recorder.Code)}
}
