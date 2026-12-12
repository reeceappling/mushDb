package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/markbates/goth"
	"github.com/markbates/goth/gothic"
	google3 "github.com/markbates/goth/providers/google"
	"github.com/reeceappling/goUtils/v2/logging"
	"github.com/reeceappling/goUtils/v2/utils"

	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	rfid "github.com/reeceappling/mushDb/api"
	"github.com/reeceappling/mushDb/api/env"
	picsRfid "github.com/reeceappling/mushDb/api/pics"
	"github.com/reeceappling/pi-pn532-i2c-Ntag21x-ws/v2/websocketSessions"
	"github.com/reeceappling/pi-pn532-i2c-Ntag21x-ws/v2/websocketSessions/shared"
	"github.com/ulule/limiter/v3"
	"github.com/ulule/limiter/v3/drivers/middleware/stdlib"
	"github.com/ulule/limiter/v3/drivers/store/memory"
	"go.mongodb.org/mongo-driver/mongo"
	"go.uber.org/zap"
	"golang.org/x/oauth2"
)

var (
	extProto   string
	extHost    string
	baseApiUrl string
)

func init() {
	extProto = os.Getenv("MAIN_API_EXTERNAL_PROTOCOL")
	extHost = os.Getenv("MAIN_API_EXTERNAL_HOST")
	baseApiUrl = fmt.Sprintf("%s://%s", extProto, extHost)
}

// TODO: SETUP ENV VARS TO BE PULLED VIA TAGS ON STRUCT

func setupDb(ctxIn context.Context) (ctx context.Context, client *mongo.Client, err error) {
	dbHostName := os.Getenv("DB_HOST_NAME")
	dbUser := os.Getenv("MONGO_INITDB_USERNAME")
	dbPass, err := getSecret("MONGO_INITDB_PASSWORD")
	if err != nil {
		panic("failed to resolve secret MONGO_INITDB_PASSWORD: " + err.Error())
	}
	dbSetupPass, err := getSecret("MONGO_INITDB_SETUP_PASSWORD")
	if err != nil {
		panic("failed to resolve secret MONGO_INITDB_SETUP_PASSWORD: " + err.Error())
	}
	dbSetupUser := os.Getenv("MONGO_INITDB_SETUP_USERNAME")
	dbHostPortStr := os.Getenv("DB_HOST_PORT")
	dbHostPort, err := strconv.Atoi(dbHostPortStr)
	if err != nil {
		println(errors.Join(errors.New("no db port configured on env var DB_HOST_PORT. Defaulting to 27017"), err).Error())
		dbHostPort = 27017
	}

	if dbUser == "" {
		err = errors.New("no MONGO_INITDB_USERNAME env var found")
		return
	}

	println("Connecting to database as initializer")
	ctxA, clientInitial, errA := rfid.NewMongoDbClient(ctxIn, dbSetupUser, dbSetupPass, dbHostName, dbHostPort)
	if errA != nil {
		return ctxA, nil, errors.Join(errors.New("failed to create MongoDB creation client"), errA)
	}
	println("Initializing DB")
	if err = rfid.Initialize(ctxA); err != nil {
		return ctxA, nil, errors.Join(errors.New("failed to initialize database"), err)
	}
	if err = clientInitial.Disconnect(ctxA); err != nil {
		return ctxA, nil, errors.Join(errors.New("failed to disconnect database on start"), err)
	}
	println("Connecting to database standard application user")
	ctx, client, err = rfid.NewMongoDbClient(ctxIn, dbUser, dbPass, dbHostName, dbHostPort)
	if err != nil {
		return ctx, nil, errors.Join(errors.New("failed to create MongoDB application client"), err)
	}
	// TODO: set db initialization health to ok?
	println("DB setup and connection complete!")
	return ctx, rfid.GetMongoClient(ctx), nil
}

//var oauthConfig *oauth2.Config // TODO: ????

const defaultHttpPort = 8080
const loginPath = "/login"

func main() {
	// TODO: When to run runtime.GC() ?
	// TODO: runtime.GoMaxProcs, maybe utilizing cpuid.CPU or https://pkg.go.dev/go.uber.org/automaxprocs
	// TODO: this is the default: runtime.GOMAXPROCS(runtime.NumCPU())
	// TODO: Go max cpu? go max mem? go gc settings?
	ctx := context.Background()
	// TODO: SETUP Health check service (also for telemetry, db, webserver, caches?, mainServer, rfidStuff). See /api/probes/health
	// Set up OpenTelemetry.// TODO: DISABLE FOR NOW
	//otelShutdown, err := gotel.SetupSDK(ctx)
	//if err != nil {
	//	fmt.Println("failed to setup telemetry: " + err.Error())
	//	os.Exit(1)
	//}
	//// Handle shutdown properly so nothing leaks.
	//defer func() {
	//	err = errors.Join(err, otelShutdown(context.Background()))
	//}()
	// TODO: SETUP OTEL LOGGER!
	//logProvOpts := []log2.LoggerOption{} // TODO: ok?
	//logger := global.GetLoggerProvider().Logger("mush-api-go", logProvOpts...) // TODO: ok name?
	//logger.Emit()
	// telem.LogInfo("telemetry initialized") // TODO: LOG THIS!
	// Setup everything else!
	ctx = setupEnvironment(ctx)
	ctx = setupPics(ctx)
	resolveGothicSessionSecret()
	ctx = setupAuthSvc(ctx, utils.Pointer(2*time.Minute), utils.Pointer(1*time.Hour))

	// adminEmail := os.Getenv("ADMIN_EMAIL") // TODO: use?

	// Setup logger
	ctx = setupLogger(ctx)

	// Get non-db env vars
	rfidRegistrySecret, googId, googSecret, webHostName, apiPort := resolveOtherSecrets(ctx)

	/*
		api is hosted internally on 8080
		actual site on cloudflare uses 443
		Web is on 3000
	*/
	//tempPortStr := ""
	//if (extProto == "https" && apiPort != 443) || (extProto == "http" && (apiPort != 80 && apiPort != defaultHttpPort)) { // TODO: 80 AND 8080 ok here?
	//	tempPortStr = fmt.Sprintf(`:%d`, apiPort)
	//}
	//apiHostPort := extHost + tempPortStr
	//baseApiUrl = fmt.Sprintf("%s://%s", extProto, apiHostPort)
	//oauthConfig = &oauth2.Config{
	//	ClientID:     googId,
	//	ClientSecret: googSecret,
	//	RedirectURL:  extHost + "/auth/google/callback",
	//	Scopes:       []string{"email", "profile", "openid"},
	//	Endpoint:     google.Endpoint,
	//}

	ctx, client, err := setupDb(ctx)
	if err != nil {
		panic("Error setting up db: " + err.Error())
	}
	defer func() { // Disconnect on shutdown
		err = client.Disconnect(ctx)
		if err != nil {
			panic("db failed to disconnect: " + err.Error()) // TODO: ok?
		}
	}()

	// Set up server and muxes
	rootMux := http.NewServeMux()
	apiMux := http.NewServeMux() // TODO: do this
	webMux := http.NewServeMux() // TODO: do this
	rfidMux := http.NewServeMux()
	sensorDataMux := http.NewServeMux()
	srv := &http.Server{
		Addr:              ":" + strconv.Itoa(apiPort), // TODO: will this work for websockets?
		ReadHeaderTimeout: 10 * time.Second,
		Handler:           rootMux,
	}

	sigterm := make(chan os.Signal, 1)
	signal.Notify(sigterm, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		switch v := <-sigterm; {
		case v == syscall.SIGTERM:
			println("Server received SIGTERM Signal")
		case v == syscall.SIGINT:
			println("Server received SIGINT Signal")
		default:

			println("Server Received Signal", "signal", v)
		}
		println("Shutting Down Server")
		// TODO: set server health to bad? maybe need to do this after the server has been shutdown

		srvCtx, cancel := context.WithTimeout(ctx, 30*time.Second) // default ecs shutdown is 30 seconds
		defer cancel()

		if err = srv.Shutdown(srvCtx); err != nil {
			println("server shutdown with unhandled error: " + err.Error())
		}

		if err = srv.Close(); err != nil {
			println("server closed with unhandled error: " + err.Error())
			return
		}
		os.Exit(42) // weird code so we can tell at a glance that we shut it down
	}()
	googleAuthProvider := google3.New(googId, googSecret, authCallbackUrlFor("google"), "email", "profile", "openid")
	guestCallbackUrl := authCallbackUrlFor("guest")
	guestAuthProvider := NewGuestProvider(guestCallbackUrl, "guest")
	goth.UseProviders(googleAuthProvider, guestAuthProvider)
	//gothic.Store = customSessionStore{} // TODO: REENABLE????

	//http.HandleFunc("/test", func(w http.ResponseWriter, r *http.Request) {
	//	_, errr := w.Write([]byte("Hello World!"))
	//	if errr != nil {
	//		println("/test failure: " + errr.Error())
	//	}
	//})

	//providersMap := map[string]string{
	//	"google": "google",
	//}
	//var keys []string
	//for k := range providersMap {
	//	keys = append(keys, k)
	//}
	////sort.Strings(keys)
	////providerIndex := &ProviderIndex{Providers: keys, ProvidersMap: providersMap}
	println("Creating Middlewares")
	// TODO: NEXT.JS LOGS! WEBPACK IS GETTING TRAPPED BY MAIN SERVER! WEBSERVER ENV VARS!
	// Setup middlewares

	cleanupFreq := 2 * time.Minute
	// TODO: rfid sessions mock readers?
	mgr := websocketSessions.NewSessionManager(&cleanupFreq, rfidRegistrySecret)
	defer mgr.Cleanup()
	// Start generating mainCollectionIds
	rfid.StartGeneratingMCIDs(ctx, 12)
	//appTracer := otel.GetTracerProvider().Tracer("mush-api")
	tracerMiddleware := func(endpointName string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // TODO: re-disable next 3 lines if traces break things!
				// TODO: remove the base domain from the url path?
				f := zap.String("requestId", uuid.New().String())
				newLogger := logging.GetLogger(r.Context()).With(f) // TODO: ensure ok!
				newCtx := logging.SetLogger(r.Context(), newLogger)
				newCtx = logging.SetSugaredLogger(newCtx, newLogger.Sugar())

				// TODO: add the url path to the context?
				//traceOpts := []trace.SpanStartOption{} // TODO: ???
				//newCtx, span := appTracer.Start(r.Context(), endpointName, traceOpts...)
				//defer span.End()
				//next.ServeHTTP(w, r.WithContext(newCtx))
				next.ServeHTTP(w, r.WithContext(newCtx))
			})
		}
	}
	ctx, rateLimiter, rfidMiddleware, internalOnlyMiddleware, webAuthMiddleware, authOrDenyMiddleware, ctxMiddleware, wrapWriter, err := setupMiddlewares(ctx, mgr, loginPath, apiPort)
	if err != nil {
		panic("Error setting up middleware: " + err.Error())
	}

	routeChildMux := func(pathWithoutTrailingSlash string, parent, child *http.ServeMux) {
		parent.Handle(pathWithoutTrailingSlash+"/", http.StripPrefix(pathWithoutTrailingSlash, child))
	}

	println("Defining endpoints")

	dbMux := http.NewServeMux()
	rootMux.Handle("/db/", http.StripPrefix("/db", dbMux))       // TODO: remove later!
	rootMux.Handle("/rfid/", http.StripPrefix("/rfid", rfidMux)) // TODO: remove after migration

	println("Defining RFID endpoints")

	routeChildMux("/api", rootMux, apiMux)
	routeChildMux("/rfid", apiMux, rfidMux)
	rfidWebsocketHandler := Middlewares(ctxMiddleware, wrapWriter, rfidMiddleware)(http.HandlerFunc(websocketSessions.ServerHandler)).ServeHTTP
	rfidReaderHandler := Middlewares(tracerMiddleware("/rfid/read"), ctxMiddleware, wrapWriter, rfidMiddleware, authOrDenyMiddleware)(rfidReadHandler).ServeHTTP                 // TODO: OPTIONS // TODO: internal only?   //  OUTPUT IS BASE 2! // DONT ALLOW USERS TO DIRECTLY HIT THIS (req should come from webserver)
	rfidWriterHandler := Middlewares(tracerMiddleware("/rfid/write"), ctxMiddleware, wrapWriter, rfidMiddleware, authOrDenyMiddleware)(rfidWriteHandler).ServeHTTP               // TODO: OPTIONS // INPUT IS BASE58. OUTPUT IS BASE 2! // DONT ALLOW USERS TO DIRECTLY HIT THIS (req should come from webserver)
	rfidReadersHandler := Middlewares(tracerMiddleware("/rfid/readers"), ctxMiddleware, wrapWriter, rfidMiddleware, internalOnlyMiddleware)(getRfidReaderNamesHandler).ServeHTTP // TODO: OPTIONS // DONT ALLOW USERS TO DIRECTLY HIT THIS (req should come from webserver)
	rfidClearHandler := Middlewares(tracerMiddleware("/rfid/clear"), ctxMiddleware, wrapWriter, rfidMiddleware, internalOnlyMiddleware)(clearRfidTagHandler).ServeHTTP           // TODO: OPTIONS // DONT ALLOW USERS TO DIRECTLY HIT THIS (req should come from webserver)
	// Must be publicly available. (external)
	// TODO: ADD OPTIONS method to all endpoints!
	// TODO: NO TRACES ON /rfid/ws?
	//rfidHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	//
	//})
	// Must be internal to docker network
	// TODO: split next 2 into get/post? or split next 4 into get/post/query/delete
	rfidMux.HandleFunc("/ws", rfidWebsocketHandler)
	rfidMux.HandleFunc("/read/{readerName}", rfidReaderHandler)
	rfidMux.HandleFunc("/write/{writerName}", rfidWriterHandler)
	rfidMux.HandleFunc("/readers", rfidReadersHandler)
	rfidMux.HandleFunc("/clear/{writerName}", rfidClearHandler)

	//TODO:webHandler := handleWebrequests
	// TODO: setup subhandlers
	// RFID HANDLERS

	// SERVER HANDLERS! (PASSTHROUGH) view, new, import
	webHostPort := 3000
	webHostPortStr := os.Getenv("WEB_HOST_INTERNAL_PORT") // only for running outside of docker compose
	if webHostPortStr != "" {
		webHostPort, err = strconv.Atoi(webHostPortStr)
		if err != nil {
			panic("invalid internal web host port: " + webHostPortStr)
		}
	} else {
		println("No/invalid web host port specified, defaulting to 3000")
	}
	passthroughConfig := newPassthroughHandlerBuilder().
		useHttps(false).
		withDestinationHost(webHostName).
		withCookies(true).
		withHeaders(true).
		withPort(webHostPort).
		withForwardedHost(extHost).
		buildConfig()

	// Proxy combo middlewares
	webAuthAdminMiddleware := rfid.GetAuthService(ctx).AuthAdminOrDenyMiddleware
	// TODO: auth admin or (auth user accessing themselves or deny) middleware

	webProxyHandler := newPassthroughHandler(passthroughConfig)
	unAuthedProxied := ctxMiddleware(webProxyHandler)
	authedProxied := ctxMiddleware(webAuthMiddleware(webProxyHandler))
	adminProxied := ctxMiddleware(webAuthAdminMiddleware(webProxyHandler))

	println("Defining webserver passthrough endpoints (external)")
	OptionsGetPost := OptionsMiddleware(http.MethodGet, http.MethodPost)
	//OptionsGetPostDelete := OptionsMiddleware(http.MethodGet, http.MethodPost, http.MethodDelete)
	OptionsGetOnly := OptionsMiddleware(http.MethodGet)
	OptionsPostOnly := OptionsMiddleware(http.MethodPost)

	// Generic Endpoints
	// K8s container check endpoints // TODO: utilize /api/probes. See exampleDoNotUse()
	//http.Handle("/health", healthHandler)
	//http.Handle("/ready", healthHandler)
	//http.Handle("/startup", healthHandler)

	// handle login
	rateLimitCtxMiddleware := func(next http.Handler) http.Handler {
		return rateLimiter(ctxMiddleware(next))
	}
	corsAuthRateLimit := Middlewares(CorsAuthMiddleware, rateLimitCtxMiddleware)
	// TODO: none of these log requests/responses. Consider adding wrapWriter middleware.
	// loginPath GET=login page, POST=login, DELETE=logout
	rootMux.Handle("/", webMux) // Web AND root-level stuff
	webMux.Handle(loginPath /* /login */, Middlewares(tracerMiddleware(loginPath), OptionsGetPost, corsAuthRateLimit, handleLoginMiddleware)(webProxyHandler))
	webMux.Handle("/logout", Middlewares(tracerMiddleware("/logout"), OptionsGetOnly, corsAuthRateLimit)(handleLogout)) // TODO: make logout button in ts! POST?
	webMux.Handle("/guestLogin", Middlewares(tracerMiddleware("/guestLogin"), OptionsPostOnly, rateLimitCtxMiddleware)(handleGuestLogin))
	webMux.Handle("/isLoggedIn", Middlewares(tracerMiddleware("/isLoggedIn"), OptionsGetOnly, rateLimitCtxMiddleware)(handleIsLoggedIn))
	// TODO: reenable for testing only! webMux.Handle("/testLogin/{emailEncoded}", rateLimitCtxMiddleware(OptionsPostOnly(handleTestLogin))) // TODO: remove later
	webMux.Handle("/auth/{provider}", Middlewares(tracerMiddleware("/auth/{provider}"), OptionsGetOnly, corsAuthRateLimit)(authProviderHandler))   // TODO: getOnly ok?
	webMux.Handle("/auth/{provider}/callback", Middlewares(tracerMiddleware("/auth/{provider}/callback"), corsAuthRateLimit)(authCallbackHandler)) // TODO: GET or POST?
	// Biometrics endpoints TODO: (maybe add biometric provider?)
	// TODO: server stores public key, encrypts a secret and sends to user. User uses their private key (unlocked by fingerprint) to decrypt the message and send it back.
	//webMux.Handle("/biometrics/fingerprint/register-start", CorsAuthMiddleware(rateLimitCtxMiddleware(http.HandlerFunc(BeginFingerprintRegistration))))   // TODO: change middlewares and handler
	//webMux.Handle("/biometrics/fingerprint/register-end", CorsAuthMiddleware(rateLimitCtxMiddleware(http.HandlerFunc(FinishFingerprintRegistration))))    // TODO: change middlewares and handler
	//webMux.Handle("/biometrics/fingerprint/register-challenge", CorsAuthMiddleware(rateLimitCtxMiddleware(biometricFingerprintRegisterChallengeHandler))) // TODO: change middlewares and handler
	//webMux.Handle("/biometrics/fingerprint/verify-challenge", CorsAuthMiddleware(rateLimitCtxMiddleware(biometricFingerprintVerifyChallengeHandler)))     // TODO: change middlewares and handler

	println("Defining admin handlers")
	whitelistuserGoHandler := Middlewares(wrapWriter, webAuthAdminMiddleware)(whitelistUserHandler) // TODO: validate works
	println("Defining admin endpoints")
	// TODO: refer to post side of /whitelistUser... http.Handle("/admin/whitelistUser", Middlewares(tracerMiddleware("/admin/whitelistUser"), ctxMiddleware, OptionsPostOnly, wrapWriter, webAuthAdminMiddleware)(whitelistUserHandler)) // TODO: options middleware?

	// TODO: ADMIN STUFF
	// TODO: user-viewer/editor for admin
	// TODO: need to be able to create new users

	println("Defining webserver proxy endpoints")
	// Proxied to react
	// Generalized react endpoints
	// TODO: add context middleware or tracer middleware?
	webMux.Handle("/_next", Middlewares(tracerMiddleware("/_next"))(unAuthedProxied)) // TODO: options middleware?
	webMux.Handle("/", Middlewares(tracerMiddleware("/"))(unAuthedProxied))           // TODO: options middleware?

	// Specific React/Next pages
	webMux.Handle("/import/{variant}", Middlewares(tracerMiddleware("/import/{variant}"), OptionsGetOnly /* TODO: ensure ok*/)(authedProxied))                 // GET import is here (import item page) // TODO: options middleware?
	webMux.Handle("/new/{variant}", Middlewares(tracerMiddleware("/new/{variant}"), OptionsGetOnly /* TODO: ensure ok*/)(authedProxied))                       // GET new item is here (new item page) // TODO: options middleware?
	webMux.Handle("/view/{variant}/{entryId}", Middlewares(tracerMiddleware("/view/{variant}/{entryId}"), OptionsGetOnly /* TODO: ensure ok*/)(authedProxied)) // GET view item is here (view item page) // TODO: options middleware?
	webMux.Handle("/list/{variant}", Middlewares(tracerMiddleware("/list/{variant}"), OptionsGetOnly /* TODO: ensure ok*/)(authedProxied))                     // GET list is here (list items page) // TODO: options middleware?
	// Error and test pages
	webMux.Handle("/error/{errTxt}", Middlewares(tracerMiddleware("/err"), OptionsGetOnly /* TODO: ensure ok*/)(webProxyHandler)) // TODO: rate limit???? ctx middleware? auth middleware? // TODO: options middleware?
	webMux.Handle("/testpage", Middlewares(tracerMiddleware("/testpage"), OptionsGetOnly /* TODO: ensure ok*/)(webProxyHandler))  // GET testpage is here (test page)       // TODO: REMOVE // TODO: options middleware?
	// Admin pages (and admin backend endpoints)
	webMux.Handle("/whitelistUser", Middlewares(tracerMiddleware("/whitelistUser"), OptionsGetPost /* TODO: ensure ok*/)(GetPostSplitterHandler(adminProxied, whitelistuserGoHandler))) // TODO: THIS! // TODO: options middleware?
	// TODO: validate email, phone, etc endpoint (for links sent to phones, emails, etc)

	println("Defining sensor data endpoints")
	// TODO: this
	// Sensor data endpoints
	routeChildMux("/sensorData", apiMux, sensorDataMux)
	//sensorDataMux.Handle("/{nodeName}", rfid.GetSensorDataHandler())           // TODO: middleware?
	//sensorDataMux.Handle("/{nodeName}/since", rfid.GetSensorDataSinceHandler()) // TODO: middleware?
	//sensorDataMux.Handle("/{nodeName}/add", rfid.AddSensorDataHandler())        // TODO: middleware?

	println("Defining db interaction endpoints")
	// TODO: CORS db middlewares?
	// Resolving Types
	routeChildMux("/db", apiMux, dbMux)
	dbMux.Handle("/pathFor/{id}", Middlewares(tracerMiddleware("/db/pathFor"), rateLimiter, ctxMiddleware /*TODO:OptionsGetOnly,*/, wrapWriter, authOrDenyMiddleware)(rfid.GetPageForIdHandler)) // TODO: DenyGuestMiddleware? // TODO: options middleware?
	// Get handlers
	// TODO: consider (probably not) changing GET to getting, POST to creating, PUT to importing?, patch to update, and DELETE to delete????
	dbMux.Handle("/get/{variant}/{id}", Middlewares(tracerMiddleware("/db/get"), rateLimiter /*TODO:OptionsGetOnly,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware)(getAnyCollectionHandler)) // TODO: options middleware?
	dbMux.Handle(imagesEndpoint+"{imageSubPath...}", Middlewares(tracerMiddleware("/db/images"), rateLimiter /*TODO:OptionsGetOnly,*/, ctxMiddleware, authOrDenyMiddleware)(getImageHandler))     // TODO: rate limiter ok here? // TODO: options middleware?
	// Creation handlers
	dbMux.Handle("/create/{variant}", Middlewares(tracerMiddleware("/db/create/{variant}"), rateLimiter /*TODO:OptionsPostOnly,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware, rfidMiddleware, rfid.DenyGuestMiddleware)(rfid.CreateHandler)) // TODO: options middleware?
	// update handlers
	dbMux.Handle("/update/{variant}/{id}", Middlewares(tracerMiddleware("/db/update"), rateLimiter /*TODO:OptionsPostOnly,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware, rfid.DenyGuestMiddleware)(rfid.UpdateHandler)) // TODO: no rfid? // TODO: options middleware?
	// import handlers
	dbMux.Handle("/import/{variant}", Middlewares(tracerMiddleware("/db/import"), rateLimiter /*TODO:OptionsPostOnly,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware, rfidMiddleware, rfid.DenyGuestMiddleware)(rfid.ImportHandler)) // TODO: options middleware?

	// delete handlers
	// TODO: enable! http.Handle("/db/delete/{endpt}/{id}", Middlewares(rateLimiter, ctxMiddleware, authOrDenyMiddleware, rfidMiddleware, rfid.AdminOnlyMiddleware)(rfid.DeleteHandler))
	// List handlers
	dbMux.Handle("/list/{variant}", Middlewares(tracerMiddleware("/db/list"), rateLimiter /*TODO:OptionsGetOnly?,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware)(rfid.ListEntriesHandler))                     // TODO: options middleware?
	dbMux.Handle("/subspeciesFor/{variant}", Middlewares(tracerMiddleware("/db/subspeciesFor"), rateLimiter, ctxMiddleware /*TODO:OptionsGetOnly,*/, wrapWriter, authOrDenyMiddleware)(rfid.ListSubspeciesHandler)) // TODO: options middleware?
	// TODO: did not have parent path before, was: http.Handle("/sessionUserProjects", Middlewares(tracerMiddleware("/sessionUserProjects"), rateLimiter /*TODO:OptionsGetOnly,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware, rfid.DenyGuestMiddleware)(rfid.SessionUserProjectsHandler)) // TODO: DenyGuestMiddleware? Will guests only have public projects??? // TODO: options middleware?
	// TODO: should move to db somehow?
	rootMux.Handle("/sessionUserProjects", Middlewares(tracerMiddleware("/sessionUserProjects"), rateLimiter /*TODO:OptionsGetOnly,*/, ctxMiddleware, wrapWriter, authOrDenyMiddleware, rfid.DenyGuestMiddleware)(rfid.SessionUserProjectsHandler)) // TODO: DenyGuestMiddleware? Will guests only have public projects??? // TODO: options middleware?
	// RedirectHandlers
	dbMux.Handle("/get/rfid/{id}", Middlewares(rateLimiter, ctxMiddleware)(getRfidHandler)) // TODO: require auth? this will let someone know if an id exists....
	// Next endpt needs no authorization, but does have a rate limiter?? // TODO: rl?
	// TODO: did not have parent path before, was:http.Handle("/options/{optionsType}", Middlewares(tracerMiddleware("/options") /*TODO:OptionsGetOnly,*/, rateLimiter, internalOnlyMiddleware)(rfid.GetOptionsHandler)) // TODO: DenyGuestMiddleware? Guests should not be changing anything...
	// TODO: should move to db somehow?
	rootMux.Handle("/options/{optionsType}", Middlewares(tracerMiddleware("/options") /*TODO:OptionsGetOnly,*/, rateLimiter, internalOnlyMiddleware)(rfid.GetOptionsHandler)) // TODO: DenyGuestMiddleware? Guests should not be changing anything...

	// TODO: static files (make sure security.txt and robots.txt are at the top level! also references to them should be top level!)
	//rootMux.Handle("/static/{filepath...}", getStaticFileHandler) // TODO: any other middlewares?

	// TODO: after ListenAndServe is called, also set api server health to ok?
	if err = srv.ListenAndServe(); err != nil {
		// TODO: set server health to bad?
		panic("failed to listen and serve for http: " + err.Error())
	}

	//srv.AddTransport(transport.MultipartForm{ // TODO: THIS!
	//	MaxUploadSize: 32 << 20, // 32 MB maximum total upload size
	//	MaxMemory:     32 << 20, // 32 MB allocated in memory before caching to disk
	//})
}
func setupEnvironment(ctxIn context.Context) context.Context {
	var envir string
	switch os.Getenv("ENVIRONMENT") { // TODO: set this!
	case "prod":
		envir = env.Prod
	case "cert":
		envir = env.Cert
	case "qual", "dev", "devl":
		envir = env.Dev
	default:
		panic("invalid environment: " + os.Getenv("ENVIRONMENT"))
	}
	return env.SetEnv(ctxIn, envir)
}
func setupPics(ctxIn context.Context) context.Context {
	picsPath := os.Getenv("PICS_PATH")
	if picsPath == "" {
		panic("env var missing for PICS_PATH")
	}
	return picsRfid.SetFilePath(ctxIn, picsPath)
}
func resolveOtherSecrets(ctx context.Context) (rfidRegistrySecret, googId, googSecret, webHostName string, apiPort int) {
	var err error = nil
	rfidRegistrySecret, err = getSecret("RFID_SECRET")
	if err != nil {
		panic("failed to resolve secret RFID_SECRET: " + err.Error())
	}
	googId, err = getSecret("GOOGLE_CLIENT_ID")
	if err != nil {
		panic("failed to resolve secret GOOGLE_CLIENT_ID: " + err.Error())
	}
	googSecret, err = getSecret("GOOGLE_CLIENT_SECRET")
	if err != nil {
		panic("failed to resolve secret GOOGLE_CLIENT_SECRET: " + err.Error())
	}
	webHostName = envVarOrDefault("WEB_HOST_INTERNAL", "web") // Can have port if not hosting on 80
	apiPort, err = strconv.Atoi(os.Getenv("API_PORT"))
	if err != nil {
		logging.GetLogger(ctx).Warn(fmt.Sprintf(`No api port configured, defaulting to port %d`, defaultHttpPort))
		apiPort = defaultHttpPort
	}
	// TODO: api is hosted internally on 8080, but the actual site on cloudflare uses 443! Web is on 3000
	return
}
func setupLogger(ctxIn context.Context) context.Context {
	// TODO: make sure logger is set up correctly
	log := logging.LoggerFactoryFor("mush-api") // TODO: ok name?
	temp := logging.SetLogger(ctxIn, log)
	return logging.SetSugaredLogger(temp, log.Sugar())
}
func setupAuthSvc(ctxIn context.Context, sessionsCleanupFreq *time.Duration, sessionTTL *time.Duration) context.Context {
	return rfid.NewAuthService(sessionsCleanupFreq, sessionTTL).OnContext(ctxIn)
}

type temp struct {
	FieldName string `env:"ENV_VAR_NAME" dockerSecret:"secretName" defaultValue:"DEFAULT_VALUE_HERE"`
}

//func parseEnvDockerStruct[T any](toSet *T) (string, error){
//	p := *toSet
//	t := reflect.TypeOf(p)
//
//	// Iterate through all fields of the struct
//	for i := 0; i < t.NumField(); i++ {
//		field := t.Field(i)
//
//		strTag := field.Tag
//		defaultValue, defaultExists := strTag.Lookup("defaultValue")
//
//		if dockerSecretName, exists := strTag.Lookup("dockerSecret"); exists {
//			// TODO: handle env var
//		}
//
//		// TODO: handle env var
//		if envVarTag, exists := strTag.Lookup("env"); exists {
//			split := strings.Split(envVarTag, ",")
//			actualVal := os.Getenv(split[0])
//			if actualVal == "" {
//				if len(split) > 1 {
//					return strings.Join(split[1:], ","), nil
//				}
//				if defaultExists {
//					return defaultValue, nil
//				}
//				return actualVal, errors.New("no default value")
//			}
//		}
//
//		//// 1. Get the entire raw tag string
//		//fmt.Printf("Field: %s, Raw Tag: %s\n", field.Name, field.Tag)
//		//
//		//// 2. Extract a specific key using Get()
//		//jsonKey := field.Tag.Get("json")
//		//fmt.Printf("  -> json key: %s\n", jsonKey)
//		//
//		//// 3. Robust extraction using Lookup()
//		//if customVal, ok := field.Tag.Lookup("custom"); ok {
//		//	fmt.Printf("  -> custom key found: %s\n", customVal)
//		//} else {
//		//	fmt.Printf("  -> custom key not found\n")
//		//}
//	}
//	if defaultExists {
//
//	}
//	return "", errors.New("nothing found")
//}

func getSecret(secretName string) (string, error) {
	path := filepath.Join("/run/secrets", secretName)
	payload, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	//// Trim trailing newlines or whitespace added by file editors // TODO: ????
	//return string(bytes.TrimSpace(payload)), nil
	return string(payload), nil
}

func resolveGothicSessionSecret() {
	sessionSecretName := "SESSION_SECRET"
	sec, err := getSecret(sessionSecretName) // TODO: unnecessary, sessionsecret is pulled in during init of gothic
	if err != nil {
		panic("failed to get goth secret: " + err.Error())
	}
	println("Gothic secret used: ", sec)
	if err = os.Setenv(sessionSecretName, sec); err != nil {
		panic("failed to set goth session secret env var: " + err.Error())

	}
}

func OptionsMiddleware(acceptableMethods ...string) SingleMiddleware {
	methods := strings.Join(acceptableMethods, ",")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				w.Header().Set("Allow", methods)
				w.Header().Set("Access-Control-Allow-Methods", methods) // TODO: only if CORS enabled?
				w.WriteHeader(http.StatusOK)                            // TODO: ok?
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
func GetPostSplitterHandler(getHandler, postHandler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			getHandler.ServeHTTP(w, r)
		case http.MethodPost:
			postHandler.ServeHTTP(w, r)
		default:
			http.Error(w, "invalid http method, must be get or post", http.StatusMethodNotAllowed)
			return
		}
	})
}

//type customSessionStore struct { // TODO: use or delete
//	svc *rfid.AuthService
//}

//func (c customSessionStore) Get(r *http.Request, name string) (*sessions.Session, error) {
//	for _, cookie := range r.Cookies() {
//		println(cookie.Name)
//		if cookie.Name == name {
//			// TODO: FIX THIS IF NEEDED
//		}
//	}
//	return nil, errors.New("implement me") // TODO: fix?
//}
//
//func (c customSessionStore) New(r *http.Request, name string) (*sessions.Session, error) {
//	//TODO implement me
//	panic("implement me")
//	return nil, errors.New("implement me") // TODO: fix?
//}
//
//func (c customSessionStore) Save(r *http.Request, w http.ResponseWriter, s *sessions.Session) error {
//	//TODO implement me
//	panic("implement me") // TODO: fix?
//	return errors.New("implement me")
//}

func internalOnlyMiddlewareCreator(validDomain string, expectedPort int) func(handler http.Handler) http.Handler {
	expDomain := fmt.Sprintf("%s:%d", validDomain, expectedPort)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqHost := r.Host
			if len(strings.Split(r.Host, ":")) == 1 {
				if r.TLS != nil {
					reqHost = r.Host + ":443" // TODO: validate ok in all cases
				} else {
					reqHost = fmt.Sprintf(`%s:%d`, r.Host, defaultHttpPort)
				}
			}
			if reqHost != expDomain {
				http.Error(w, "Internal requests only expected at this endpoint. Invalid host or port", http.StatusForbidden)
				return
			}
			r.Header.Set("x-forwarded-host", "mush.appli.ng") // TODO: ok?
			next.ServeHTTP(w, r)
		})
	}
}

//func ReqTrackingMiddleWare(handler http.Handler) http.Handler { // TODO: USE OR DELETE
//	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//		ctx := r.Context()
//		// TODO: setup logger
//		//consoleLoggerCore := zapcore.NewCore(zapcore.NewConsoleEncoder(zap.NewDevelopmentConfig().EncoderConfig), zapcore.AddSync(os.Stdout), zapcore.DebugLevel)
//		//otelLoggerCore := otelzap.NewCore("mush-api-go", otelzap.WithLoggerProvider(global.GetLoggerProvider()))
//		//core := zapcore.NewTee(
//		//	otelLoggerCore,
//		//	consoleLoggerCore,
//		//)
//		//sugar := zap.New(core).Sugar()
//		log := logging.GetLogger(ctx)
//
//		requestPath := r.URL.Path
//		var requestId string
//		// Set request path on request
//		log = log.WithStringKVP(request.Path, requestPath)
//		// Set request and trace ids (trace only if span exists)
//		log, requestId = log.Fork(request.Id)
//		ctx = request.SetPath(ctx, requestPath)
//		ctx = request.WithId(ctx, &requestId)
//		//if span, ok := tracer.SpanFromContext(ctx); ok {
//		//	span.SetTag(request.Id, requestId)
//		//	span.SetBaggageItem(request.Id, requestId)
//		//	traceId := span.Context().TraceID() // TODO: get traceId from elsewhere?
//		//	log = log.WithTraceId(ctx, strconv.Itoa(int(traceId)))
//		//}
//
//		defer log.Sync() //nolint:errcheck
//
//		handler.ServeHTTP(w, r.WithContext(logging.SetLogger(ctx, log)))
//
//		//now := time.Now()
//		//// TODO: ensure works properly
//		//wrappedWriter := NewResponseWriterWrapper(w, func() {
//		//	w.Header().Set("reqTimeMs", strconv.Itoa(int(time.Since(now).Milliseconds())))
//		//}) // reqTimeMs header will exist on responses
//		//handler.ServeHTTP(wrappedWriter, r.WithContext(logging.SetLogger(ctx, log)))
//	})
//}

//
//func NewResponseWriterWrapper(w http.ResponseWriter, onRespond func()) WrappedResponseWriter {
//	return WrappedResponseWriter{
//		TwoHundredOrAboveHeaderWritten: false,
//		internal:                       w,
//		onRespond:                      onRespond,
//	}
//}

//type ProviderIndex struct {
//	Providers    []string
//	ProvidersMap map[string]string
//}

//type WrappedResponseWriter struct {
//	TwoHundredOrAboveHeaderWritten bool
//	internal                       http.ResponseWriter
//	onRespond                      func()
//}
//
//func (w WrappedResponseWriter) Header() http.Header {
//	return w.internal.Header()
//}
//func (w WrappedResponseWriter) Write(bs []byte) (int, error) {
//	// Will call WriteHeader(200)before bytes are written
//	if !w.TwoHundredOrAboveHeaderWritten {
//		w.onRespond()
//		w.TwoHundredOrAboveHeaderWritten = true
//	}
//
//	return w.internal.Write(bs)
//}
//func (w WrappedResponseWriter) WriteHeader(statusCode int) {
//	if w.TwoHundredOrAboveHeaderWritten {
//		return
//	}
//	if statusCode >= 200 {
//		w.onRespond()
//		w.TwoHundredOrAboveHeaderWritten = true
//	}
//	w.internal.WriteHeader(statusCode) // TODO: handle 1XX/2XX/???
//}

type DualContext struct { // TODO: MOVE THIS AND ENSURE newDualContext is working properly in the context middleware!
	a, b context.Context
}

func newDualContext(a, b context.Context) context.Context {
	return DualContext{a: a, b: b}
}
func (ctx DualContext) Deadline() (deadline time.Time, ok bool) {
	aDl, ok := ctx.a.Deadline()
	if !ok {
		return aDl, ok
	}
	bDl, ok := ctx.b.Deadline()
	if aDl.Before(bDl) {
		return aDl, ok
	}
	return bDl, ok
}
func (ctx DualContext) Done() <-chan struct{} {
	out := make(chan struct{})
	go func() {
		defer close(out)
		select {
		case val := <-ctx.a.Done():
			out <- val
		case val := <-ctx.b.Done():
			out <- val
		}
	}()
	return out
}
func (ctx DualContext) Err() error {
	return errors.Join(ctx.a.Err(), ctx.b.Err())
}
func (ctx DualContext) Value(key any) any {
	if val := ctx.a.Value(key); val != nil {
		return val
	}
	return ctx.b.Value(key)
}

func CorsAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*") // TODO: fix?
		next.ServeHTTP(w, r)
	})
}

func setupMiddlewares(ctxIn context.Context, mgr *websocketSessions.SessionManager, loginPath string, apiPort int) (
	ctx context.Context,
	rateLimiter, rfidMiddleware, internalOnlyMiddleware, webAuthMiddleware, internalAuthMiddleware func(http.Handler) http.Handler,
	ctxMiddleware, wrapWriter func(http.Handler) http.Handler,
	err error) {
	// PicsPath and rfid middleware
	// Pics path middleware
	picsPath := os.Getenv("PICS_PATH")
	if picsPath == "" {
		panic("env var missing for PICS_PATH")
	}
	ctx = picsRfid.SetFilePath(ctxIn, picsPath)
	wrapWriter = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrappedWriter := &WriterWrapper{
				internal: w,
				log:      logging.GetLogger(r.Context()).Logger, // TODO: with? sugared logger or no?
			}
			next.ServeHTTP(wrappedWriter, r)
			wrappedWriter.FlushLog()
		})
	}
	ctxMiddleware = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			comboContext := newDualContext(ctx, r.Context())
			updatedRequest := r.WithContext(comboContext)
			next.ServeHTTP(w, updatedRequest)
		})
	}
	rfidMiddleware = mgr.Middleware()

	// Rate limiter
	//rateLimitCount, rateLimitPeriod := int64(150), 5*time.Minute // TODO: reenable for prod
	rateLimitCount, rateLimitPeriod := int64(150), time.Minute
	// Rate limiter
	rate := limiter.Rate{ // TODO: TURN
		Period: rateLimitPeriod,
		Limit:  rateLimitCount,
	}
	rateLimiterStorageOptions := limiter.StoreOptions{
		Prefix:          "rateLimiterDefault",           // TODO: ????
		CleanUpInterval: limiter.DefaultCleanUpInterval, // TODO: ?????
	}
	// memory.NewCache() // TODO: anything in here?
	// TODO: limiter.WithClientIPHeader()
	// TODO: limiter.GetIP()
	// TODO: limiter.GetIPWithMask()
	// TODO: limiter.NewRateFromFormatted()
	// TODO: limiter.WithIPv4Mask()
	// TODO: limiter.WithIPv6Mask()
	limiterOpts := []limiter.Option{
		limiter.WithTrustForwardHeader(true), // TODO: trust header?
	}
	rateLimiterUnderlying := limiter.New(memory.NewStoreWithOptions(rateLimiterStorageOptions), rate, limiterOpts...)
	rateLimiter = stdlib.NewMiddleware(rateLimiterUnderlying).Handler

	// Direction and auth middleware
	// Direction middleware
	internalOnlyMiddleware = internalOnlyMiddlewareCreator("api", apiPort)
	// Auth Middleware
	svc := rfid.GetAuthService(ctx)
	webAuthMiddleware = svc.AuthOrRedirectMiddleware(loginPath)
	internalAuthMiddleware = svc.AuthOrDenyMiddleware

	return
}

func envVarOrDefault(varName, defaultResult string) string {
	result := os.Getenv(varName)
	if result == "" {
		println("env var " + varName + " missing, defaulting to " + defaultResult)
		return defaultResult
	}
	return result
}

//var handleUserPassLogin http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
//	ctx := r.Context()
//	bs, err := io.ReadAll(r.Body)
//	err = errors.Join(err, r.Body.Close())
//	if err != nil {
//		http.Error(w, "failed to read userPass body: "+err.Error(), http.StatusBadRequest)
//		return
//	}
//	req := userPassLoginRequest{}
//	if err = json.Unmarshal(bs, &req); err != nil {
//		http.Error(w, "failed to unmarshal request: "+err.Error(), http.StatusBadRequest)
//		return
//	}
//	// TODO: brought over from userPassLoginHandler
//	var usr rfid.User                 // TODO: LOAD!
//	salt, expectedFinalHash := "", "" // TODO: GET SALT AND EXPECTED FINAL HASH BASED ON USER
//	combinedWithSalt := []byte(req.HashedPass + salt)
//	h := sha256.New()
//	if _, err = h.Write(combinedWithSalt); err != nil {
//		http.Error(w, "failed to compute hash: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	if expectedFinalHash != string(h.Sum(nil)) {
//		http.Error(w, "invalid login credentials", http.StatusUnauthorized)
//		return
//	}
//	sessId, err := rfid.GetAuthService(ctx).SigninPassAuthedUser(ctx, usr)
//	if err != nil {
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//	println("created new session id for guest: " + sessId)
//	session, err := gothic.Store.New(r, string(sessId))
//	if err != nil {
//		// TODO: delete session?
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//	err = gothic.StoreInSession(rfid.SessionIdKey, string(sessId), r, w)
//	if err != nil {
//		// TODO: delete session? If not already saved, then no?
//		//session.Options.MaxAge = -1 // delete session
//		err = errors.Join(errors.New("sessId storage fail"), err)
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//	if err = gothic.Store.Save(r, w, session); err != nil {
//		http.Error(w, "failed so save session: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	redirectToBasePage(r, w)
//}

var handleGuestLogin http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	println("signing in as guest user...") // TODO: del!
	sessId, err := rfid.GetAuthService(ctx).SigninGuestUser()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	println("created new session id for guest: " + sessId)
	session, err := gothic.Store.New(r, string(sessId)) // TODO: split all below this into newGothSession(r, sessId)? and use in handleUserPassLogin as well
	if err != nil {
		// TODO: delete guest session?
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	err = gothic.StoreInSession(rfid.SessionIdKey, string(sessId), r, w)
	if err != nil {
		// TODO: delete guest session? If not already saved, then no?
		//session.Options.MaxAge = -1 // delete session
		err = errors.Join(errors.New("sessId storage fail"), err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err = gothic.Store.Save(r, w, session); err != nil {
		http.Error(w, "failed so save session: "+err.Error(), http.StatusInternalServerError)
		return
	}
	redirectToBasePage(r, w)
}

type isLoggedInResponse struct {
	UserType string  `json:"userType"`
	UserId   *string `json:"userId,omitempty"`
}

var isLoggedInInternalHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // TODO: validate works correctly
	auth, err := rfid.GetAuthInfo(r.Context())
	if err != nil { // TODO: may not need error handler?
		http.Error(w, "failed to get auth info: "+err.Error(), http.StatusInternalServerError)
		return
	}
	acctType := auth.AccountType
	resp := isLoggedInResponse{ // TODO: make this just return perms?
		UserType: acctType.String(),
	}
	if !acctType.IsGuest() {
		resp.UserId = &auth.Email
	}
	bsOut, err := json.Marshal(resp)
	if err != nil {
		http.Error(w, "failed to marshal result bytes: "+err.Error(), http.StatusInternalServerError)
		return
	}
	_, err = w.Write(bsOut)
	rfid.HandleHttpWriteError(err)
})

func isLoggedInErrorHandler(e error) http.Handler { // TODO: validate works the way we want
	return http.HandlerFunc(func(w2 http.ResponseWriter, r *http.Request) {
		http.Error(w2, "Error checking logged-in status: "+e.Error(), http.StatusInternalServerError)
		return
	})
}

var isLoggedInNotLoggedInHandler http.Handler = nil                                                                                  // TODO: what here?                                                                              // TODO: ensure ok
var handleIsLoggedIn = rfid.MiddlewareAuthOnContext(isLoggedInInternalHandler, isLoggedInNotLoggedInHandler, isLoggedInErrorHandler) // TODO: validate works correctly!
//var handleGetMyPermissionsError = func(e error)http.Handler{
//	errTxt := "failed to get permissions"
//	status := http.StatusNotFound
//	if e != nil {
//		errTxt += ": " + e.Error()
//		status = http.StatusInternalServerError
//	}
//	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//		http.Error(w, errTxt, status)
//		return
//	})
//}
//var handleGetMyPermissions = rfid.MiddlewareAuthOnContext(isLoggedInInternalHandler, handleGetMyPermissionsError(nil), handleGetMyPermissionsError) // TODO: validate works correctly!
//func handleTestLogin(w http.ResponseWriter, r *http.Request) {
//	ctx := r.Context()
//	email, err := rfid.UrlDecodeString(r.PathValue("emailEncoded"))
//	if err != nil {
//		http.Error(w, "failed to decode email from request path: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//
//	sessId, err := rfid.GetAuthService(ctx).SigninTestUser(email)
//	if err != nil {
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//	println("created new session id (" + string(sessId) + ") for test user: " + email)
//	session, err := gothic.Store.New(r, string(sessId))
//	if err != nil {
//		// TODO: delete test session?
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//	err = gothic.StoreInSession(rfid.SessionIdKey, string(sessId), r, w)
//	if err != nil {
//		// TODO: delete test session? If not already saved, then no?
//		//session.Options.MaxAge = -1 // delete session
//		err = errors.Join(errors.New("sessId storage fail"), err)
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//	if err = gothic.Store.Save(r, w, session); err != nil {
//		http.Error(w, "failed so save session: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	redirectToBasePage(r, w)
//}

func handleLoginMiddleware(viewHandler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			viewHandler.ServeHTTP(w, r) // GET THE LOGIN PAGE
			return
		case http.MethodPost: // TODO: DELETE
			time.Sleep(1500 * time.Millisecond) // Make user wait for login, lower likelihood of attack
			println("SHOULD NEVER BE HIT")      // TODO: THIS IS GETTING HIT!
			// TODO: handleUserPassLogin(w, r)
			http.Error(w, "Unsupported http request method: "+http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		//case http.MethodDelete:
		//	handleLogout.ServeHTTP(w, r) // TODO: ensure ok
		default:
			http.Error(w, "Unsupported http request method: "+http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		}
	})
}

//type userPassLoginRequest struct {
//	Username   string `json:"username"`
//	HashedPass string `json:"hashedPass"`
//}
//
//func userPassLoginHandler(w http.ResponseWriter, r *http.Request) {
//
//	// TODO: LOGIN WITH HASHED PASS
//
//	//ctx := r.Context()
//	//var usr rfid.User
//	//// TODO: get user via database from username (or email?)
//	//// TODO: ENSURE USER DOES NOT ALREADY HAVE A SESSION?
//	//sessId, email, err := rfid.GetAuthService(ctx).SigninPassAuthedUser(ctx, usr)
//	//if err != nil {
//	//	http.Error(w, "failed to sign in with password", http.StatusInternalServerError)
//	//	return
//	//}
//	//err = gothic.StoreInSession(rfid.SessionIdKey, string(sessId), r, w)
//	//if err != nil {
//	//	http.Error(w, "sessId storage fail:"+err.Error() , http.StatusInternalServerError)
//	//	return
//	//}
//	//return nil
//	//// TODO: CREATE NEW SESSION FOR USER, AND RETURN SESSION
//	http.Error(w, "userpass login not implemented yet!", http.StatusNotImplemented)
//	return
//}

func handleUserAuthedViaGoth(ctx context.Context, user goth.User, w http.ResponseWriter, r *http.Request) error {
	authSvc := rfid.GetAuthService(ctx)
	provider := r.PathValue("provider")
	var sessId rfid.SessionId
	var err error
	switch provider {
	case "google":
		sessId, _, err = authSvc.SigninGoogleAuthedUser(ctx, user) // TODO: ???
		if err != nil {
			return errors.Join(errors.New("authSvc google signin fail"), err)
		}
		// TODO: USERPASS LOGIN?????
	default:
		sessId, err = authSvc.SigninGuestUser() // TODO: ???
		if err != nil {
			return errors.Join(errors.New("authSvc guest signin fail"), err)
		}
	}

	err = gothic.StoreInSession(rfid.SessionIdKey, string(sessId), r, w)
	if err != nil {
		return errors.Join(errors.New("sessId storage fail"), err)
	}
	return nil
}

//func getSessionValue(session *sessions.Session, key string) (string, error) {
//	value := session.Values[key]
//	if value == nil {
//		return "", fmt.Errorf("could not find a matching session for this request")
//	}
//
//	rdata := strings.NewReader(value.(string))
//	r, err := gzip.NewReader(rdata)
//	if err != nil {
//		return "", err
//	}
//	s, err := io.ReadAll(r)
//	if err != nil {
//		return "", err
//	}
//
//	return string(s), nil
//}

func getDestinationFromAuthRequest(r *http.Request) string {
	if dst := r.URL.Query().Get("destination"); dst != "" {
		return dst
	}
	return "/?noDst=true"
}

var authProviderHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	providerName := r.PathValue("provider")
	if providerName == "guest" {
		handleGuestLogin(w, r)
		return
	}

	q := r.URL.Query()
	q.Add("provider", "google")
	customParamsFromMap := func(m map[string]string) string {
		sb := strings.Builder{}
		ct := 0
		for k, v := range m {
			if ct != 0 {
				sb.Write([]byte("|"))
			}
			sb.Write(fmt.Appendf(nil, "%s=%s", k, v))
			ct++
		}
		return sb.String()
	}
	customParams := customParamsFromMap(map[string]string{
		"destination": getDestinationFromAuthRequest(r),
		"provider":    "google",
	})
	q.Add("state", customParams) // Combine
	r.URL.RawQuery = q.Encode()

	user, err := gothic.CompleteUserAuth(w, r)
	if err == nil {

		if err = handleUserAuthedViaGoth(r.Context(), user, w, r); err != nil {
			println("failed to handle user auth: " + err.Error()) // TODO: del?
			http.Error(w, "failed to handle user auth: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_, err = w.Write([]byte("OK!"))
		rfid.HandleHttpWriteError(err)
		return
		// t, _ := template.New("foo").Parse(userTemplate)
		//t.Execute(w, gothUser)
	}

	//gothic.BeginAuthHandler(w, r) // TODO: ???
	url, err := gothic.GetAuthURL(w, r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, err = fmt.Fprintln(w, "error in gothic.GetAuthURL: ", err) // TODO: handle err?
		rfid.HandleHttpWriteError(err)
		return
	}

	http.Redirect(w, r, url, http.StatusTemporaryRedirect) // TODO: permanent redirect??
}

//type SessionCookieStore struct {
//	internal *rfid.AuthService
//	sessions.Store
//}
//
//const sessionCookieName = "SessionId"

//func (store SessionCookieStore) Get(r *http.Request, name string) (*sessions.Session, error){
//	c, err := r.Cookie(sessionCookieName)
//	if err != nil {
//		return nil, err
//	}
//	res := store.internal.GetSession(rfid.SessionId(c.Value), true)
//	if res.Err != nil {
//		return nil, res.Err
//	}
//	sess := sessions.NewSession(store, c.Value)
//	return &sessions.Session{
//		ID:      c.Value,
//	}, nil
//}
//
//// New should create and return a new session.
////
//// Note that New should never return a nil session, even in the case of
//// an error if using the Registry infrastructure to cache the session.
//func (store SessionCookieStore) New(r *http.Request, name string) (*sessions.Session, error){
//	c, err := r.Cookie(sessionCookieName)
//	if err != nil {
//		return nil, err
//	}
//	store.internal.SessionForEmail()
//	res := store.internal.GetSession(rfid.SessionId(c.Value), true)
//	if res.Err != nil {
//		return nil, res.Err
//	}
//	return &sessions.Session{
//		ID:      c.Value,
//	}, nil
//}
//
//// Save should persist session to the underlying store implementation.
//func (store SessionCookieStore) Save(r *http.Request, w http.ResponseWriter, s *sessions.Session) error {
//	// TODO: this
//}

func addDestinationToUrl(basePath string, destination string) string {
	if destination == "" {
		return basePath
	}
	q := url.Values{}
	q.Set("destination", destination)
	return basePath + "?" + q.Encode()

}

type stateMap map[string]string

func (sm stateMap) updateRequest(r *http.Request) error {
	if r == nil {
		return errors.New("request cannot be nil")
	}
	if r.URL == nil {
		return errors.New("url cannot be nil")
	}
	// TODO: update url?
	// Update query params based on state param returned from google
	updatedQuery := r.URL.Query()
	for stateKey, queryKey := range map[string]string{
		"destination": "destination",
		"provider":    "provider",
	} {
		if stateVal, exists := sm[stateKey]; exists {
			updatedQuery.Set(queryKey, stateVal)
		}
	}
	r.URL.RawQuery = updatedQuery.Encode()
	// TODO: update body?
	// TODO: update method?
	// TODO: update host?
	// TODO: update headers?
	// TODO: update cookies?
	return nil
}

func getStateMap(r *http.Request) (stateMap, error) {
	returnedState := r.URL.Query().Get("state")
	// Split out state and custom parameters
	parts := strings.Split(returnedState, "|")
	sm := make(map[string]string, len(parts))
	for _, part := range parts {
		keyval := strings.Split(part, "=") // TODO: ensure no equals in strings otherwise!
		if len(keyval) != 2 {
			println("malformed state for part: " + part)
			continue
		}
		sm[keyval[0]] = keyval[1]
	}
	return sm, nil
}

func getStateMapAndUpdateRequest(r *http.Request) error {
	sm, err := getStateMap(r)
	if err != nil {
		return err
	}
	return sm.updateRequest(r)

}

func removeCookie(c *http.Cookie, w http.ResponseWriter) {
	c.MaxAge = -1 // Set maxAge negative to remove cookie
	http.SetCookie(w, c)
}

var authCallbackHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	println("hit callback. request was " + r.Method)
	// check for state params (from google) and update the request (params, etc) as needed
	err := getStateMapAndUpdateRequest(r)
	if err != nil {
		http.Error(w, "failed to get or utilize stateMap returned to auth callback: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Clear cookies if needed
	provider := r.PathValue("provider")
	callbackPath := addDestinationToUrl(fmt.Sprintf(`/auth/%s/callback`, provider), r.URL.Query().Get("destination"))
	// If too many cookies, remove the cookies
	sessCookies := r.CookiesNamed("_gothic_session")
	c, err := r.Cookie("_gothic_session")
	if err != nil {
		println("no gothic session cookie")
	} else {
		//println("session cookie", c.Name, c.Value)
	}
	if len(sessCookies) > 1 { // TODO: or >0? should probably be 0
		if err != nil {
			println("not finding cookie should never happen here!")
			http.Error(w, "not finding cookie should never happen here!", http.StatusInternalServerError)
			return
		}
		removeCookie(c, w)
		http.Redirect(w, r, callbackPath, http.StatusTemporaryRedirect)
		return
	}

	// TODO: ensure goth storage expirations match our storage expirations
	// TODO: OVERHAUL THE COOKIE STORAGE???
	user, err := gothic.CompleteUserAuth(w, r)
	if err != nil {
		println("failed to auth in callback", err.Error()) // TODO: del
		if strings.Contains(err.Error(), "state token mismatch") {
			err = gothic.Logout(w, r)
			if err != nil {
				println("failed to logout: " + err.Error())
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, callbackPath, http.StatusTemporaryRedirect)
			return
		}
	}

	// Loop back on initial failure
	switch provider {
	case "google":
		err = handleUserAuthedViaGoth(ctx, user, w, r)
		if err != nil {
			http.Error(w, "failed in handleUserAuthedViaGoth: "+err.Error(), http.StatusInternalServerError)
			return
		}
	default:
		// TODO: ?????
	}

	_, err = r.Cookie("_gothic_session")
	if err != nil {
		println("no cookie after auth", err.Error()) // TODO: ensure ok
		//http.Error(w, "no cookie after auth", http.StatusInternalServerError) // TODO: fix?
		//return
	}
	//http.SetCookie(w, c) // TODO: if this works do it everywhere? May not be needed!
	redirectToBasePage(r, w)
}

func redirectToBasePage(r *http.Request, w http.ResponseWriter) {
	ctx := r.Context()
	dst := r.URL.Query().Get("destination")
	if dst == "" {
		env.LogIfDev(ctx, "dst not on query")
		dst = baseApiUrl
	} else {
		// TODO: urlDecode? Probably dont need
	}
	env.LogIfDev(ctx, "redirecting to: "+dst)
	http.Redirect(w, r, dst, http.StatusTemporaryRedirect) // TODO: REDIRECT!
}

var handleLogout = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	sessId, err := rfid.SessionIdFromRequest(r)
	if err != nil {
		http.Error(w, "failed to get session id from request: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// TODO: ENSURE USERPASS LOGIN uses the custom session store?
	err = errors.Join(
		rfid.GetAuthService(r.Context()).LogoutSession(sessId),
		gothic.Logout(w, r),
	)
	if err != nil {
		http.Error(w, "logout failure: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Location", loginPath) // TODO: set to login! (with correct return url?)
	w.WriteHeader(http.StatusTemporaryRedirect)
})

type passthroughHandlerBuilder struct {
	redirectWithHttps bool
	host              string
	port              int
	copyCookies       bool
	copyHeaders       bool
	forwardedHost     *string
}
type passthroughHandlerConfig passthroughHandlerBuilder

func newPassthroughHandlerBuilder() passthroughHandlerBuilder {
	return passthroughHandlerBuilder{
		redirectWithHttps: false,
		host:              "localhost",
		port:              -1,
		copyHeaders:       true,
		copyCookies:       true,
	}
}

func (conf passthroughHandlerBuilder) withDestinationHost(hostName string) passthroughHandlerBuilder {
	conf.host = hostName
	return conf
}
func (conf passthroughHandlerBuilder) withPort(port int) passthroughHandlerBuilder {
	conf.port = port
	return conf
}
func (conf passthroughHandlerBuilder) withForwardedHost(hostname string) passthroughHandlerBuilder {
	conf.forwardedHost = &hostname
	return conf
}
func (conf passthroughHandlerBuilder) useHttps(useHttps bool) passthroughHandlerBuilder {
	conf.redirectWithHttps = useHttps
	return conf
}
func (conf passthroughHandlerBuilder) withCookies(retainCookies bool) passthroughHandlerBuilder {
	conf.copyCookies = retainCookies
	return conf
}
func (conf passthroughHandlerBuilder) withHeaders(retainHeaders bool) passthroughHandlerBuilder {
	conf.copyHeaders = retainHeaders
	return conf
}
func (conf passthroughHandlerBuilder) buildConfig() passthroughHandlerConfig {
	return passthroughHandlerConfig(conf)
}

func newPassthroughHandler(config passthroughHandlerConfig) http.HandlerFunc {
	protocol := map[bool]string{true: "https", false: "http"}[config.redirectWithHttps]
	finalHost := config.host
	if config.port > 0 {
		finalHost = fmt.Sprintf("%s:%d", config.host, config.port)
	}

	return func(w http.ResponseWriter, r *http.Request) {
		//ctx := r.Context()
		defer r.Body.Close()
		weburl := protocol + "://" + finalHost + r.URL.Path
		println("passing through to " + weburl)
		req, err := http.NewRequest(r.Method, weburl, r.Body)
		if err != nil {
			http.Error(w, "Failed to create req: "+err.Error(), http.StatusInternalServerError)
			return
		}
		req.Header = r.Header
		if config.forwardedHost != nil {
			req.Header.Set("x-forwarded-host", *config.forwardedHost)
		}
		//for key, vals := range r.Header {
		//	req.Header.Set(key, vals[0])
		//}
		// Set session header if exists

		//perms, err := rfid.GetAuthInfo(ctx)
		//if err == nil && perms.Opts != nil { // TODO: THIS IS EW
		//	optsBytes, err := json.Marshal(perms.Opts)
		//	if err != nil {
		//		// TODO: something here?
		//	}
		//	req.Header.Set(rfid.AuthPermsContextHeaderKey, string(optsBytes))
		//}
		for _, c := range r.Cookies() {
			req.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			println("passthrough failure, " + err.Error())
			http.Error(w, "Failed to do "+err.Error(), http.StatusInternalServerError)
			return
		}
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			errMsg := "Failed to read from http " + err.Error()
			println(errMsg)
			http.Error(w, errMsg, http.StatusInternalServerError)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			println(fmt.Sprintf("passthrough failure, status: %s, status code: %d", resp.Status, resp.StatusCode))
		}

		// RELAY HEADERS AS NEEDED
		// TODO: REMOVE AUTH PERMS HEADERS?
		for k, v := range resp.Header {
			w.Header().Set(k, v[0])
		}

		//http.SetCookie(w, &http.Cookie{
		//	Username:        "ApplingSession",
		//	Value:       "",
		//	Quoted:      false,
		//	Path:        "",
		//	Domain:      "",
		//	Expires:     time.Time{},
		//	RawExpires:  "",
		//	MaxAge:      0,
		//	Secure:      false,
		//	HttpOnly:    false,
		//	SameSite:    0,
		//	Partitioned: false,
		//	Raw:         "",
		//	Unparsed:    nil,
		//})
		// TODO: THIS w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)

		if _, err = w.Write(out); err != nil {
			println("failed to write response")
		}
	}
}

//func setupFilePathMiddleware(filePath string) func(next http.Handler) http.Handler {
//	return func(next http.Handler) http.Handler {
//		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//			next.ServeHTTP(w, r.WithContext(picsRfid.SetFilePath(r.Context(), filePath)))
//		})
//	}
//}

const imagesEndpoint = "/images/" // MUST match PicsEndpoint in PicWithNotes.tsx. (actually resolves to /db/images) // TODO: use?
var getImageHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	// TODO: make sure authed?
	ctx := r.Context()
	imgSubPath := r.PathValue("imageSubPath")
	if imgSubPath == "" {
		http.Error(w, "image name must not be blank", http.StatusBadRequest)
		return
	}
	bytes, externallyCacheable, err := picsRfid.GetPic(ctx, imgSubPath)
	if err != nil {
		if false {
			println(externallyCacheable) // TODO: use
		}
		if errors.Is(err, os.ErrNotExist) {
			//println("file does not exist!") // TODO: fix
			http.Error(w, "image not found", http.StatusNotFound)
			return
		}
		http.Error(w, "Error retrieving image. "+err.Error(), http.StatusInternalServerError)
		return
	}
	// TODO: handle externallyCacheable
	_, err = w.Write(bytes)
	if err != nil {
		rfid.HandleHttpWriteError(err)
	}
}

//var rootHandler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//	_, err := w.Write([]byte("an apple a day: from " + r.URL.Path)) //nolint:errcheck // TODO: DO WE EVEN WANT THE ROOT TO RESPOND?
//	if err != nil {
//		rfid.HandleHttpWriteError(err)
//	}
//})

// // TODO: use this somewhere!
// // getItemTypeForId request body is just a base58 string of the mainCollectionId
//
//	func getItemTypeForId() http.Handler {
//		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//			defer r.Body.Close()
//			bs, err := io.ReadAll(r.Body)
//			if err != nil {
//				http.Error(w, "Error reading body: "+err.Error(), http.StatusInternalServerError)
//				return
//			}
//			req := rfid.MainCollectionId{}
//			if err = json.Unmarshal(bs, &req); err != nil {
//				http.Error(w, "Error parsing body: "+err.Error(), http.StatusInternalServerError)
//				return
//			}
//			itemType, err := rfid.FindItemTypeForId(r.Context(), req)
//			if err != nil {
//				http.Error(w, "Error finding item type: "+err.Error(), http.StatusInternalServerError)
//				return
//			}
//			_, err = w.Write([]byte(itemType.EntryType()))
//			if err != nil {
//				rfid.HandleHttpWriteError(err)
//			}
//
//		})
//	}
//
//	func getRfidHandler() http.Handler {
//		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//			ctx := r.Context()
//			id := r.PathValue("id")
//			idBytes := []byte(id)
//			if len(idBytes) != rfid.RfidByteSize {
//				http.Error(w, "invalid id format. Must be 8 bytes", http.StatusBadRequest)
//				return
//			}
//			item, err := rfid.GetMainCollectionItemWithId(ctx, [rfid.RfidByteSize]byte(idBytes))
//			if err != nil {
//				if errors.Is(err, mongo.ErrNoDocuments) {
//					http.Error(w, "not found: "+err.Error(), http.StatusNotFound)
//					return
//				}
//				http.Error(w, "failed to retrieve item: "+err.Error(), http.StatusInternalServerError)
//				return
//			}
//			user, err := rfid.GetAuthInfo(ctx)
//			if err != nil {
//				http.Error(w, "failed to retrieve user: "+err.Error(), http.StatusInternalServerError)
//				return
//			}
//			// Validate user can read this entry
//			if item.Permissions().HighestPermFor(user) == nil {
//				http.Error(w, "permission denied", http.StatusForbidden)
//				return
//			}
//			out, err := json.Marshal(item)
//			if err != nil {
//				http.Error(w, "failed to marshal item", http.StatusInternalServerError)
//				return
//			}
//
//			_, err = w.Write(out)
//			if err != nil {
//				rfid.HandleHttpWriteError(err)
//			}
//		})
//	}
//
//	var getStaticFileHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
//		ctx := r.Context()
//		bs, err := picsRfid.GetStaticFile(r.PathValue("filepath"))
//		if err != nil {
//			env.LogIfDev(ctx, "failed to get static file: "+err.Error())
//			if errors.Is(err, os.ErrNotExist) {
//				http.Error(w, "file not found", http.StatusNotFound)
//			} else {
//				http.Error(w, "failed to get static file: "+err.Error(), http.StatusInternalServerError)
//			}
//		} else {
//			h := w.Header()
//			h.Set("Cache-Control", "public")
//			h.Set("max-age", "86400") // 86400==1day
//			_, err = w.Write(bs)
//			rfid.HandleHttpWriteError(err)
//		}
//	}
var getRfidHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) { // TODO: validate works properly!
	ctx := r.Context()
	id, err := rfid.UrlDecodeString(r.PathValue("id"))
	if err != nil {
		env.LogIfDev(ctx, "failed to url decode string")
		http.Error(w, "failed to url decode string: "+err.Error(), http.StatusInternalServerError)
		return
	}
	mainCollId, err := rfid.StandardizeMainCollectionId(id)
	if err != nil {
		http.Error(w, "failed to standardize main collection id: "+err.Error(), http.StatusBadRequest)
		return
	}
	typ, err := rfid.GetEntryTypeForId(ctx, *mainCollId)
	if err != nil {
		http.Error(w, "failed to get entry type for id: "+err.Error(), http.StatusNotFound)
		return
	}
	newUrl := fmt.Sprintf(`%s/view/%s/%s`, baseApiUrl, typ, id) // TODO: dynamic domain!
	http.Redirect(w, r, newUrl, http.StatusFound)
}
var getAnyCollectionHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	// TODO: put all images from gotten stuff into the LRU cache?
	ctx := r.Context()
	id, err := rfid.UrlDecodeString(r.PathValue("id"))
	if err != nil {
		env.LogIfDev(ctx, "failed to url decode string")
		http.Error(w, "failed to url decode string: "+err.Error(), http.StatusInternalServerError)
		return
	}

	entryType := r.PathValue("variant")
	var bytes []byte
	env.LogIfDev(ctx, "getting "+entryType+" "+id)
	isRecipe := strings.HasSuffix(entryType, "Recipe")
	switch entryType {
	case "project": // Items with possible spaces in names but abnormal perms
		out, err := rfid.GetAltCollectionItem[*rfid.Project](ctx, id, &rfid.Project{})
		if err != nil {
			env.LogIfDev(ctx, "failed to get project: "+err.Error())
			http.Error(w, "failed to get project: "+err.Error(), http.StatusInternalServerError)
			return
		}
		user, err := rfid.GetAuthInfo(ctx)
		if err != nil {
			env.LogIfDev(ctx, "Failed to get authinfo: "+err.Error())
			http.Error(w, "Failed to get authinfo: "+err.Error(), http.StatusInternalServerError)
			return
		}
		var uats = "guest"      // TODO: del
		uat := user.AccountType // TODO: del
		if uat.IsAdmin() {      // TODO: del
			uats = "Admin" // TODO: del
		} else { // TODO: del
			if uat.IsRegular() { // TODO: del
				uats = "Regular user" // TODO: del
			} // TODO: del
		} // TODO: del
		env.LogIfDev(ctx, fmt.Sprintf(`Getting page for user %s, who is %s`, user.Email, uats)) // TODO: del
		if !user.IsAdmin() && out.Private {
			if user.AccountType.IsGuest() {
				env.LogIfDev(ctx, "guests are not authorized to view this project") // TODO: reveals too much info, given we already grabbed the project
				http.Error(w, "permission denied for project", http.StatusForbidden)
				return
			}
			if !out.Perms.ForUser(user.Email).CanRead() {
				env.LogIfDev(ctx, "permission denied to user for project") // TODO: reveals too much info, given we already grabbed the project
				http.Error(w, "perm denied to user for project", http.StatusForbidden)
				return
			}
		}
		bytes, err = json.Marshal(out)
		if err != nil {
			http.Error(w, "failed to marshal itemType", http.StatusInternalServerError)
			return
		}
		if out.Private {
			w.Header().Set("doIndex", "false")
		} else {
			w.Header().Set("doIndex", "true")
		}
	case "species", "subspecies": // Items with possible spaces in names but which have normal perms
		// TODO: handle alternate names? Return a link to the proper page?
		var blankItem rfid.PermissionedAltCollectionItem[string]
		switch strings.ToLower(entryType) {
		case "species":
			blankItem = &rfid.Species{}
		case "subspecies":
			blankItem = &rfid.Subspecies{}
		default:
			panic("spsubsp neither, should never happen!")
		}

		out, err := rfid.GetAltCollectionItem[rfid.PermissionedAltCollectionItem[string]](ctx, id, blankItem)
		// TODO: if prev works then delete this comment!
		// out, err := rfid.GetAltCollectionItem[rfid.PermissionedAltCollectionItem[string]](ctx, id, map[string]rfid.PermissionedAltCollectionItem[string]{
		//	"species":    &rfid.Species{},
		//	"subspecies": &rfid.Subspecies{},
		//}[strings.ToLower(entryType)])
		if err != nil {
			http.Error(w, "failed to get alt collection itemType: "+err.Error(), http.StatusInternalServerError)
			return
		}
		user, err := rfid.GetAuthInfo(ctx)
		if err != nil {
			http.Error(w, "Failed to get authinfo: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if out.Permissions().HighestPermFor(user) == nil { // TODO: validate working ok
			http.Error(w, "permission denied for sp/subsp", http.StatusForbidden)
			return
		}
		bytes, err = json.Marshal(out)
		if err != nil {
			http.Error(w, "failed to marshal itemType", http.StatusInternalServerError)
			return
		}
		if out.Permissions().BlanketPerm.CanRead() {
			w.Header().Set("doIndex", "true") // TODO: VALIDATE WORKING!!!!! only index fully public pages?
		} else {
			w.Header().Set("doIndex", "false") // TODO: VALIDATE WORKING!!!!! only index fully public pages?
		}
	case "user": // User (can have @)
		w.Header().Set("doIndex", "false")
		// Get the requested user
		decodedId, err := rfid.UrlDecodeString(id)
		if err != nil {
			http.Error(w, "failed to decode user email: "+err.Error(), http.StatusInternalServerError)
			return
		}
		out, err := rfid.GetAltCollectionItem(ctx, decodedId, &rfid.User{})
		if err != nil {
			http.Error(w, "failed to get alt collection itemType: "+err.Error(), http.StatusInternalServerError)
			return
		}
		// Validate user is either admin or the user they want to view
		user, err := rfid.GetAuthInfo(ctx)
		if err != nil {
			http.Error(w, "Failed to get authinfo: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if !user.IsAdmin() {
			if user.Email != out.Email {
				http.Error(w, "non-admins cannot view other users", http.StatusForbidden)
				return
			}
		}
		bytes, err = json.Marshal(out)
		if err != nil {
			http.Error(w, "failed to marshal itemType", http.StatusInternalServerError)
			return
		}
	// Cases which are alt colls with base58->binary ids
	case "agarBatch", "agarRecipe", "jarRecipe", "grainBatch", "lcRecipe", "pcRun", "sale", "substrateRecipe", "substrateBatch", "transfer": // TODO: grainWaterJar?
		var possibleName = id
		var failedToGetAltId = false
		altId, err := rfid.StandardizeAltCollectionId(id)
		if err != nil {
			failedToGetAltId = true
			if !isRecipe {
				http.Error(w, "failed to standardize alt coll id: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		tryGetRecipe := func(inputItem rfid.PermissionedAltCollectionItem[rfid.AlternateCollectionId]) (rfid.PermissionedAltCollectionItem[rfid.AlternateCollectionId], error) {
			if !failedToGetAltId {
				if altId != nil {
					outTemp, errTemp := rfid.GetAltCollectionItem(ctx, *altId, inputItem)
					if errTemp == nil || (!isRecipe) {
						return outTemp, errTemp
					}
				} else {
					if !isRecipe {
						return nil, errors.New("should never happen in tryGetRecipe")
					}
				}
			}
			tempOut, tempErr := rfid.GetRecipeWithName(ctx, possibleName, inputItem) // TODO: ensure name-overlap does not cause problems here!
			if tempErr == nil {
				// TODO: REDIRECT TO THE CORRECT URL? OR JUST SWAP THE URL IN THE BROWSER?
			}
			return tempOut, tempErr
		}
		var out rfid.PermissionedAltCollectionItem[rfid.AlternateCollectionId]
		switch entryType {
		case "agarBatch":
			temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.AgarBatch{})
			out, err = temp, errr
		case "agarRecipe":
			temp, errr := tryGetRecipe(&rfid.AgarRecipe{})
			//temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.AgarRecipe{}) // TODO: handle recipe name?
			out, err = temp, errr
		case "grainBatch":
			temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.GrainBatch{})
			out, err = temp, errr
			//out = temp
		case "jarRecipe":
			temp, errr := tryGetRecipe(&rfid.JarRecipe{})
			//temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.JarRecipe{}) // TODO: handle recipe name?
			out, err = temp, errr
		case "lcRecipe":
			temp, errr := tryGetRecipe(&rfid.LcRecipe{})
			//temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.LcRecipe{}) // TODO: handle recipe name?
			out, err = temp, errr
		case "pcRun":
			temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.PCRun{})
			out, err = temp, errr
		case "sale":
			temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.Sale{})
			out, err = temp, errr
		case "substrateBatch":
			temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.SubstrateBatch{})
			out, err = temp, errr
		case "substrateRecipe":
			temp, errr := tryGetRecipe(&rfid.SubstrateRecipe{})
			//temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.SubstrateRecipe{}) // TODO: handle recipe name?
			out, err = temp, errr
		case "transfer":
			temp, errr := rfid.GetAltCollectionItem(ctx, *altId, &rfid.Transfer{})
			out, err = temp, errr
		default:
			env.LogIfDev(ctx, "invalid entry type in getAnyCollHandler: "+entryType)
			http.Error(w, "invalid entry type in getAnyCollHandler: "+entryType, http.StatusBadRequest)
			return
		}
		if err != nil {
			env.LogIfDev(ctx, "failed to get alt collection itemType: "+err.Error())
			http.Error(w, "failed to get alt collection itemType: "+err.Error(), http.StatusInternalServerError)
			return
		}
		authinfo, err := rfid.GetAuthInfo(ctx)
		if err != nil {
			env.LogIfDev(ctx, "Failed to get authinfo: "+err.Error())
			http.Error(w, "Failed to get authinfo: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if out.Permissions().HighestPermFor(authinfo) == nil {
			env.LogIfDev(ctx, "item requested cannot be read by this user: "+err.Error())
			http.Error(w, "item requested cannot be read by this user: "+err.Error(), http.StatusForbidden)
			return
		}
		bytes, err = json.Marshal(out)
		if err != nil {
			env.LogIfDev(ctx, "failed to marshal itemType")
			http.Error(w, "failed to marshal itemType", http.StatusInternalServerError)
			return
		}
		if out.Permissions().BlanketPerm.CanRead() {
			w.Header().Set("doIndex", "true")
		} else {
			w.Header().Set("doIndex", "false")
		}
		//tempBs, err := json.MarshalIndent(out, "", "  ") // TODO: del
		//if err != nil {
		//	env.LogIfDev(ctx, "failed to marshal itemType: "+err.Error())
		//	http.Error(w, "failed to marshal itemType: "+err.Error(), http.StatusInternalServerError)
		//	return
		//}
		//env.LogIfDev(ctx, "returning item: "+string(tempBs))
	default: // Main collection ids
		mainCollItem, err := rfid.MainCollItemForEntryType(entryType)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// ensure id is in correct format
		mainCollId, err := rfid.StandardizeMainCollectionId(id)
		if err != nil {
			http.Error(w, "failed to standardize main collection id: "+err.Error(), http.StatusBadRequest)
			return
		}
		out, err := rfid.GetMainCollectionItem(ctx, *mainCollId, mainCollItem)
		if err != nil {
			env.LogIfDev(ctx, "failed to get mainCollItem for "+string(mainCollId.ToBinaryCollectionId().ToBase58Bytes())+": "+err.Error())
			http.Error(w, "failed to get main collection itemType: "+err.Error(), http.StatusInternalServerError)
			return
		}
		user, err := rfid.GetAuthInfo(r.Context())
		if err != nil {
			http.Error(w, "failed to get auth info: "+err.Error(), http.StatusUnauthorized)
			return
		}
		//perms := out.Permissions()
		userPermOnEntry := out.Permissions().HighestPermFor(user)
		if userPermOnEntry == nil {
			http.Error(w, "item requested cannot be read by this user", http.StatusForbidden)
			return
		}
		//can := "read" // TODO: del if unused
		//if *userPermOnEntry == true {
		//	can = "write"
		//}
		//env.LogIfDev(ctx, "user "+user.Email+" got item and can "+can) // TODO: del?
		bytes, err = json.Marshal(out)
		if err != nil {
			http.Error(w, "failed to marshal itemType: "+err.Error(), http.StatusInternalServerError)
			return
		}
		//if perms.BlanketPerm.CanRead() { // TODO: reeenable and fix
		//	w.Header().Set("doIndex", "true")
		//	// TODO: if public, set all pictures to cacheable????
		//	pictureUrls := []string{} // TODO: FIX!
		//	for _, path := range pictureUrls {
		//		// TODO: on updates, if changed from public to nonpublic, make sure to remove publicity!
		//		publicPath := out.EntryType() + "/" + string(mainCollId.AsBase58())
		//		// TODO: insert this into an LRU cache?
		//		// TODO: check the LRU cache when retrieving a file....
		//	}
		//
		//	println("got a public item. Should set all associated pictures to cacheable...")
		//} else {
		//	w.Header().Set("doIndex", "false")
		//}
		//tempBs, err := json.MarshalIndent(out, "", "  ") // TODO: del
		//if err != nil {
		//	env.LogIfDev(ctx, "failed to marshal itemType: "+err.Error())
		//	http.Error(w, "failed to marshal itemType: "+err.Error(), http.StatusInternalServerError)
		//	return
		//}
		//env.LogIfDev(ctx, "returning item: "+string(tempBs))
	}
	_, err = w.Write(bytes)
	if err != nil {
		rfid.HandleHttpWriteError(err)
	}
	return
}
var whitelistUserHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	var email string
	defer r.Body.Close()
	bs, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read body: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := json.Unmarshal(bs, &email); err != nil {
		http.Error(w, "failed to unmarshal email: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// whitelist the user!
	rfid.UserWhitelist.Add(email)
}

//var upgrader = websocket.Upgrader{
//	CheckOrigin: func(r *http.Request) bool {
//		return true
//		//return r.Header.Get("Origin") == "<http://yourdomain.com>" // TODO: this to protect against Cross-Site websocket hijacking (CSWSH)
//	},
//}

// TODO: below this is rfid stuff! CONSIDER MOVING!

const goodTestRfid = "goodTestRfid"
const badTestRfid = "badTestRfid"

func withGoodBadTestWriters(actualWriters []string) []string {
	out := make([]string, 2, len(actualWriters)+2)
	out[0] = goodTestRfid
	out[1] = badTestRfid
	out = append(out, actualWriters...)
	return out
}

var getRfidReaderNamesHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	mgr := websocketSessions.GetSessionManager(r.Context())
	if mgr == nil {
		http.Error(w, websocketSessions.ErrNoSessionManager.Error(), http.StatusInternalServerError)
		return
	}
	rfidReaderSessions := mgr.Sessions()
	totalSessions := rfidReaderSessions
	_ = env.IfNotProd(r.Context(), func() error { // TODO: del later
		totalSessions = withGoodBadTestWriters(totalSessions)
		return nil
	})

	out, err := json.Marshal(totalSessions)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}

	if _, err = w.Write(out); err != nil {
		fmt.Println("error writing getRfidReaderNamesHandler response:", err)
	}
}

var (
	invalidAcceptHeader     = "invalid Accept header"
	unsupportedHttpMethod   = "unsupported http method"
	unacceptableContentType = "invalid Content-Type"
)

var rfidReadHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	readerName := shared.RfidReaderName(r.PathValue("readerName"))
	println("trying to read from reader: " + readerName)
	ctx := r.Context()
	err := env.IfNotProd(ctx, func() error { // TODO: del later?
		if readerName == goodTestRfid { // TODO: remove later
			// TODO: multiple? not just one id?
			_, err := w.Write([]byte(rfid.EmptyTestPlateBinaryId().AsBase58()))
			if err != nil {
				println("failed to write internal result", err)
			}
			return errors.New("wrote")
		} else if readerName == badTestRfid {
			http.Error(w, "bad test rfid reader/writer selected", http.StatusInternalServerError)
			return errors.New("wrote")
		}
		return nil
	})
	if err != nil {
		return
	}

	if r.Method != http.MethodGet {
		println("invalid method") // TODO: del
		http.Error(w, unsupportedHttpMethod, http.StatusBadRequest)
		return
	}
	headers := r.Header
	if headers.Get("Content-Type") != "text/html" {
		println("invalid content type header") // TODO: del
		http.Error(w, unacceptableContentType, http.StatusBadRequest)
		return
	}

	if r.Header.Get("Accept") != "text/html" {
		println("invalid accept header") // TODO: del
		http.Error(w, invalidAcceptHeader, http.StatusBadRequest)
		return
	}
	println("trying to read rfid") // TODO: del
	binaryUID, err := rfid.GetService().ReadRfid(ctx, readerName)
	if err != nil {
		println("read error " + err.Error()) // TODO: del
		// TODO: what type of error?
		http.Error(w, "failed to read rfid: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html")
	_, err = w.Write(rfid.MainCollectionId(binaryUID).AsBase58().Bytes())
	if err != nil {
		println("failed to write reader result", err)
	}
}

//type writeTagRequest struct {
//	Secret string
//	Data   []byte // TODO: make sure we're ok with this being []byte? In-transit should be base58, but immediately become base2 in memory?
//}

// TODO: consider moving to reader/internal side?
var rfidWriteHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	ctx := r.Context()
	if r.Header.Get("Accept") != "text/html" {
		http.Error(w, invalidAcceptHeader, http.StatusBadRequest)
		return
	}

	toWrite, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "unable to read request body: "+err.Error(), http.StatusBadRequest)
		return
	}
	toWriteB58 := rfid.Base58Str(toWrite) // TODO: this is base58?!
	toWriteBytes, err := toWriteB58.ToMainCollectionId()
	if err != nil {
		http.Error(w, "unable to read request body. Invalid base58: "+err.Error(), http.StatusBadRequest)
	}
	//req := writeTagRequest{}
	//if err = json.Unmarshal(bodyIn, &req); err != nil {
	//	http.Error(w, "invalid request body structure", http.StatusBadRequest)
	//	return
	//}
	if r.Method != "POST" {
		http.Error(w, unsupportedHttpMethod, http.StatusBadRequest)
		return
	}
	headers := r.Header
	if headers.Get("Content-Type") != "application/json" {
		http.Error(w, unacceptableContentType, http.StatusBadRequest)
		return
	}
	writerName := shared.RfidReaderName(r.PathValue("writerName"))
	err = env.IfNotProd(r.Context(), func() error { // TODO: del later?
		if writerName == goodTestRfid {
			_, err = w.Write(toWriteB58.Bytes())
			if err != nil {
				println("failed to write internal result", err)
			}
			return errors.New("wrote")
		} else if writerName == badTestRfid {
			http.Error(w, "bad test rfid reader/writer selected", http.StatusInternalServerError)
			return errors.New("wrote")
		}
		return nil
	})
	if err != nil {
		return
	}

	err = rfid.GetService().WriteRfid(ctx, writerName, toWriteBytes)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html")
	_, err = w.Write([]byte(toWriteB58)) // TODO: is this still ok if incoming was base58? Probably want to unmarshal into a binary one instead
	if err != nil {
		println("failed to write internal result", err)
	}
}

var clearRfidTagHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete { // TODO: implement
		http.Error(w, unsupportedHttpMethod, http.StatusBadRequest)
		return
	}
	if r.Header.Get("Accept") != "text/html" { // TODO: implement
		http.Error(w, invalidAcceptHeader, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	toWriteBytes := [8]byte{0, 0, 0, 0, 0, 0, 0, 0} // TODO: ok?
	writerName := shared.RfidReaderName(r.PathValue("writerName"))
	validResponse := []byte("Cleared")               // TODO: ok?
	err := env.IfNotProd(r.Context(), func() error { // TODO: del later?
		if writerName == goodTestRfid {
			_, err := w.Write(validResponse)
			if err != nil {
				println("failed write response", err)
			}
			return errors.New("wrote")
		} else if writerName == badTestRfid {
			http.Error(w, "bad test rfid reader/writer selected", http.StatusInternalServerError)
			return errors.New("wrote")
		}
		return nil
	})
	if err != nil {
		return
	}
	readWriter := rfid.GetService()
	if err := readWriter.WriteRfid(ctx, writerName, toWriteBytes); err != nil {
		http.Error(w, "failed to write rfid: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html")
	_, err = w.Write(validResponse)
	if err != nil {
		println("failed to clear rfid tag on writer: "+writerName, err)
	}
}

// TODO: everything below this is for guest sessions, consider moving to its own file!

//	func authUrlFor(providerName string) string {
//		return fmt.Sprintf(`%s/auth/%s`, baseApiUrl, providerName)
//	}
func authCallbackUrlFor(providerName string) string {
	return fmt.Sprintf(`%s/auth/%s/callback`, baseApiUrl, providerName) // TODO: add state to the auth callback url to ensure we have destination params?
}

var _ goth.Provider = &GuestLoginProvider{}
var _ goth.Session = &guestSession{}

func NewGuestProvider(callbackUrl string, providerName ...string) *GuestLoginProvider {
	name := "guest"
	if len(providerName) > 0 {
		name = providerName[0]
	}
	return &GuestLoginProvider{
		CallbackUrl:  callbackUrl,
		providerName: &name,
	}
}

type GuestLoginProvider struct { // TODO: USE THIS?
	CallbackUrl  string
	providerName *string
	Config       oauth2.Config
}

func (p *GuestLoginProvider) Name() string {
	if p.providerName != nil {
		return *p.providerName // TODO: ok?
	}
	return "guestProvider"
}

func (p *GuestLoginProvider) SetName(name string) {
	newName := name
	p.providerName = &newName
}

func (p *GuestLoginProvider) BeginAuth(state string) (goth.Session, error) {
	return &guestSession{
		AuthURL:      p.Config.AuthCodeURL(state), // TODO: fix the state
		AccessToken:  "",                          // TODO: fixme!
		RefreshToken: "",                          // TODO: fixme!
		ExpiresAt:    time.Time{},                 // TODO: fixme!
		IDToken:      "",                          // TODO: fixme!
	}, nil
}

func (p *GuestLoginProvider) UnmarshalSession(data string) (goth.Session, error) {
	// UnmarshalSession will unmarshal a JSON string into a session.
	sess := &guestSession{}
	err := json.NewDecoder(strings.NewReader(data)).Decode(sess)
	return sess, err
}

func (p *GuestLoginProvider) FetchUser(session goth.Session) (goth.User, error) {
	sess, ok := session.(*guestSession)
	if !ok {
		return goth.User{}, errors.New("was not guest session")
	}
	user := goth.User{
		AccessToken:  sess.AccessToken,
		Provider:     p.Name(),
		RefreshToken: sess.RefreshToken,
		ExpiresAt:    sess.ExpiresAt,
		IDToken:      sess.IDToken,
	}

	// Extract the user data we got from Google into our goth.User.
	user.Name = "guest"
	user.FirstName = ""
	user.LastName = ""
	user.NickName = "guest"
	user.Email = ""
	user.AvatarURL = ""
	user.UserID = ""
	return user, nil
}

func (p *GuestLoginProvider) Debug(_ bool) {
	// No-op
}

func (p *GuestLoginProvider) RefreshToken(refreshToken string) (*oauth2.Token, error) {
	token := &oauth2.Token{RefreshToken: refreshToken}
	//ts := p.config.TokenSource(goth.ContextForClient(http.DefaultClient), token)
	//newToken, err := ts.Token()
	var err error
	newToken := token
	if err != nil {
		return nil, err
	}
	return newToken, err
}

func (p *GuestLoginProvider) RefreshTokenAvailable() bool {
	return true
}

type guestSession struct {
	AuthURL      string
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	IDToken      string
}

func (s guestSession) GetAuthURL() (string, error) {
	if s.AuthURL == "" {
		return "", errors.New(goth.NoAuthUrlErrorMessage)
	}
	return s.AuthURL, nil
}

func (s guestSession) Marshal() string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (s *guestSession) Authorize(provider goth.Provider, params goth.Params) (string, error) {
	//p := provider.(*guestLoginProvider)
	accessToken := rand.Text() // TODO: fix?
	refreshToken := rand.Text()
	//token, err := p.config.Exchange(goth.ContextForClient(p.Client()), params.Get("code")) // TODO: reenable
	//if err != nil {
	//	return "", err
	//}
	//
	//if !token.Valid() {
	//	return "", errors.New("Invalid token received from provider")
	//}

	s.AccessToken = accessToken
	s.RefreshToken = refreshToken
	s.ExpiresAt = time.Now().Add(1 * time.Hour)
	return accessToken, nil
}

//var corsAllowedOrigins = []string{
//	"https://mush.appli.ng",
//	"http://web", // TODO: ok?
//	"http://api", // TODO: likely don't need
//}

// TODO: USE THIS WHERE NEEDED
//func enableCors(w *http.ResponseWriter, r *http.Request) {
//	origin := r.Header.Get("Origin")
//	if origin == "*" {
//		// TODO: what here?
//	} else if slices.Contains(corsAllowedOrigins, origin) {
//		(*w).Header().Set("Access-Control-Allow-Origin", origin)
//	}
//
//	(*w).Header().Set("Access-Control-Allow-Credentials", "true")
//	(*w).Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS") // TODO: which
//	(*w).Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, Authorization")    // TODO: ok? probably need more
//	(*w).Header().Set("Access-Control-Max-Age", "Content-Type, Authorization")                  // Specifies how long preflight results can be cached            // TODO: ok? probably need more
//	(*w).Header().Set("Access-Control-Expose-Headers", "Accept, Content-Type, Authorization")   // Lists headers accessible to JavaScript            // TODO: fix
//	/*
//		Access-Control-Allow-Origin: Specifies allowed origins or *.
//		Access-Control-Allow-Methods: Lists allowed HTTP methods.
//		Access-Control-Allow-Headers: Lists allowed HTTP headers.
//		Access-Control-Allow-Credentials: Indicates if credentials are permitted.
//		Access-Control-Expose-Headers: Lists headers accessible to JavaScript.
//		Access-Control-Max-Age: Defines the preflight cache duration.
//	*/
//}

//var (
//	webAuthn *webauthn.WebAuthn
//	_        PasskeyUser = &rfid.User{} // TODO: delete later
//)
//func init(){
//	origin := "mush.appli.ng"
//	wconfig := &webauthn.Config{
//		RPDisplayName: "Go Webauthn",    // Display Name for your site  // TODO: fix
//		RPID:          "mush.appli.ng",             // Generally the FQDN for your site    // TODO: fix
//		RPOrigins:     []string{origin}, // The origin URLs allowed for WebAuthn    // TODO: fix?
//	}
//	var err error = nil
//	if webAuthn, err = webauthn.New(wconfig); err != nil {
//		fmt.Printf("[FATA] %s", err.Error())
//		os.Exit(1)
//	}
//
//}
//
//type PasskeyUser interface {
//	webauthn.User
//	AddCredential(*webauthn.Credential)
//	UpdateCredential(*webauthn.Credential)
//}
//
//type PasskeyStore interface {
//	GetUser(userName string) PasskeyUser
//	SaveUser(PasskeyUser)
//	GetSession(token string) webauthn.SessionData
//	SaveSession(token string, data webauthn.SessionData)
//	DeleteSession(token string)
//}
//
//func BeginFingerprintRegistration(w http.ResponseWriter, r *http.Request) {
//	userPerms, err := rfid.GetAuthInfo(r.Context())
//	if err != nil {
//		http.Error(w, "failed to get user for request: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	user, err := userPerms.GetUser(r.Context())
//	if err != nil {
//		http.Error(w, "failed to get user for request: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	//authSvc := rfid.GetAuthService(r.Context())
//
//	options, session, err := webAuthn.BeginRegistration(user)
//	if err != nil {
//		msg := fmt.Sprintf("can't begin registration: %s", err.Error())
//		http.Error(w, msg, http.StatusBadRequest)
//		return
//	}
//
//	// Make a session key and store the sessionData values
//	t := uuid.New().String()
//	datastore.SaveSession(t, *session) // TODO: save the session????
//
//	JSONResponse(w, t, options, http.StatusOK) // return the options generated with the session key
//	// options.publicKey contain our registration options
//}
//
//func FinishFingerprintRegistration(w http.ResponseWriter, r *http.Request) {
//	// Get the session key from the header
//	t := r.Header.Get("Session-Key")
//	// Get the session data stored from the function above
//	session := datastore.GetSession(t) // FIXME: cover invalid session
//
//	// In out example username == userID, but in real world it should be different   user := datastore.GetUser(string(session.UserID)) // Get the user
//
//	credential, err := webAuthn.FinishRegistration(user, session, r)
//	if err != nil {
//		msg := fmt.Sprintf("can't finish registration: %s", err.Error())
//		l.Printf("[ERRO] %s", msg)
//		JSONResponse(w, "", msg, http.StatusBadRequest)
//
//		return
//	}
//
//	// If creation was successful, store the credential object
//	user.AddCredential(credential)
//	datastore.SaveUser(user)
//	// Delete the session data
//	datastore.DeleteSession(t)
//
//	l.Printf("[INFO] finish registration ----------------------/")
//	JSONResponse(w, "", "Registration Success", http.StatusOK) // Handle next steps
//}
//
//type challengePayload struct {
//	Challenge string
//	// TODO: any more?
//}
//
//func generateRegistrationOptions(rpID string, rpName string, userName string) (payload challengePayload, err error) {
//	// TODO: DO THIS!
//}
//
//var biometricFingerprintRegisterChallengeHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
//	ctx := r.Context()
//	options, sessionData, err := BeginRegistration
//	config, err := configuration.Load([]string{"config.yaml"}, true, nil) // TODO: fix
//	if err != nil {
//		panic(err)
//	}
//
//	authorizer := webauthn.New()
//	//const { generateRegistrationOptions, verifyRegistrationResponse } = require('@simplewebauthn/server');
//	rpId := "localhost"        // TODO: change!
//	rpName := "My Application" // TODO: change!
//	userName := "emailHere"    // TODO: change!
//	payload, err := generateRegistrationOptions(rpId, rpName, userName)
//	if err != nil {
//		http.Error(w, "failed to generate registration options: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	bs, err := json.Marshal(payload)
//	if err != nil {
//		http.Error(w, "failed to marshal registration options: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	_, err = w.Write(bs)
//	rfid.HandleHttpWriteError(err)
//	//try {
//	//	const challengePayload = await generateRegistrationOptions({
//	//	rpID: 'localhost',
//	//	rpName: 'My Application',
//	//	userName: req.user.id,
//	//});
//	//	if (challengePayload) {
//	//	res.json({ code: 200, data: challengePayload, status: 'success' });
//	//} else {
//	//	res.json({ code: 500, message: 'Something went wrong. Please contact your administrator.', status: 'error' });
//	//}
//	//} catch (err) {
//	//	console.error(err);
//	//	res.status(500).json({ message: 'Internal Server Error' });
//	//}
//	// TODO: OVERHAUL!
//}
//
//type verifResp struct {
//	RegistrationInfo RegistrationInfo
//	Verified         bool
//}
//type RegistrationInfo struct {
//	// TODO: fix!
//}
//
//func verifyRegistrationResponse(expectedChallenge, expectedOrigin, expectedRPID string, response any /* TODO: what type?*/) (verifResp, error) {
//	// TODO: this!
//	return verifResp{}, errors.New("not implemented")
//}
//func saveFingerprint(userId string, registrationInfo RegistrationInfo) error {
//	// TODO: this!
//	return errors.New("not implemented")
//}
//
//var biometricFingerprintVerifyChallengeHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
//	ctx := r.Context()
//	expChallenge := ""      // req.body.challenge // TODO: fix
//	expOrigin := ""         // TODO: fix
//	expRPID := ""           // TODO: fix
//	reqBodyCredential := "" // req.body.credential // TODO: fix!
//	verificationResult, err := verifyRegistrationResponse(expChallenge, expOrigin, expRPID, reqBodyCredential)
//	if err != nil {
//		http.Error(w, "failed to verify registration response: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	user, err := rfid.GetAuthInfo(ctx) // TODO: ensure ok here...
//	if err != nil {
//		http.Error(w, "failed to get user info: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	// Save the fingerprint information to the database
//	if err = saveFingerprint(user.Email, verificationResult.RegistrationInfo); err != nil {
//		http.Error(w, "failed to save fingerprint: "+err.Error(), http.StatusInternalServerError)
//		return
//	}
//	_, err = w.Write([]byte("Biometric Registration Successful!"))
//	rfid.HandleHttpWriteError(err)
//	// TODO: OVERHAUL!
//	//const { generateRegistrationOptions, verifyRegistrationResponse } = require('@simplewebauthn/server');
//	//try {
//	//	const verificationResult = await verifyRegistrationResponse({
//	//	expectedChallenge: req.body.challenge,
//	//	expectedOrigin: 'https://myapp.example.com',
//	//	expectedRPID: 'myapp.example.com',
//	//	response: req.body.credential,
//	//});
//	//	if (verificationResult.verified) {
//	//	// Save the fingerprint information to the database
//	//	await saveFingerprint(req.user.id, verificationResult.registrationInfo);
//	//	res.json({ code: 200, status: 'success', message: 'Biometric Registration Successful!' });
//	//} else {
//	//	res.json({ code: 500, message: 'Invalid user!', status: 'error' });
//	//}
//	//} catch (err) {
//	//	console.error(err);
//	//	res.status(500).json({ message: 'Internal Server Error' });
//	//}
//	// TODO: OVERHAUL!
//}

func Middlewares(mws ...SingleMiddleware) SingleMiddleware {
	return func(next http.Handler) http.Handler {
		out := next
		for _, mw := range slices.Backward(mws) {
			out = mw(out)
		}
		return out
	}
}

type SingleMiddleware func(http.Handler) http.Handler

type WriterWrapper struct {
	internal http.ResponseWriter
	log      *zap.Logger
	body     bytes.Buffer
}

func (w *WriterWrapper) Header() http.Header {
	return w.internal.Header()
}

func (w *WriterWrapper) Write(bs []byte) (n int, err error) {
	// Keep full response body in memory for one final log entry.
	_, _ = w.body.Write(bs)
	n, err = w.internal.Write(bs)
	if err != nil {
		w.log.Error("failed to write response bytes", zap.String("error", err.Error()))
	} else {
		w.log.Info("successfully wrote response bytes: " + string(bs))
	}
	return
}
func (w *WriterWrapper) WriteHeader(statusCode int) {
	w.internal.WriteHeader(statusCode)
	w.log.Info(fmt.Sprintf("wrote status code: %d", statusCode))
	w.log = w.log.With(zap.Any("statusCodes", statusCode))
}
func (w *WriterWrapper) FlushLog() {
	w.log.Info(string(w.body.Bytes()))
}
