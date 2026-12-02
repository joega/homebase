package weather

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func radarTestCapabilities(times string) string {
	return `<?xml version="1.0"?><WMS_Capabilities xmlns="http://www.opengis.net/wms" version="1.3.0"><Capability><Request><GetMap><Format>image/png</Format></GetMap></Request><Layer><CRS>EPSG:3857</CRS><Layer><Name>conus_bref_qcd</Name><EX_GeographicBoundingBox><westBoundLongitude>-130</westBoundLongitude><eastBoundLongitude>-60</eastBoundLongitude><southBoundLatitude>20</southBoundLatitude><northBoundLatitude>55</northBoundLatitude></EX_GeographicBoundingBox><Dimension name="time" units="ISO8601">` + times + `</Dimension><Style><Name>radar_reflectivity</Name></Style></Layer></Layer></Capability></WMS_Capabilities>`
}
func radarTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}
func radarTestImageResponse(data []byte) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(bytes.NewReader(data))}
}

func TestRadarUsesExactLatestObservedTimeAndBoundedFixedViewport(t *testing.T) {
	now := safetyTestNow()
	latest := now.Add(-2 * time.Minute)
	body := radarTestPNG(t, 512, 512)
	calls := 0
	provider := NewRadar(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if r.URL.Host != "opengeo.ncep.noaa.gov" || r.URL.Path != "/geoserver/conus/conus_bref_qcd/ows" || q.Get("version") != "1.3.0" {
			t.Fatalf("wrong fixed radar provider: %s", r.URL)
		}
		switch q.Get("request") {
		case "GetCapabilities":
			return safetyTestResponse(200, "application/xml", radarTestCapabilities(latest.Format(time.RFC3339)+","+now.Add(-12*time.Minute).Format(time.RFC3339))), nil
		case "GetMap":
			if q.Get("time") != latest.Format(time.RFC3339) || q.Get("layers") != "conus_bref_qcd" || q.Get("styles") != "radar_reflectivity" || q.Get("crs") != "EPSG:3857" || q.Get("width") != "512" || q.Get("height") != "512" || q.Get("transparent") != "true" || q.Get("format") != "image/png" {
				t.Fatalf("incorrect observed frame query: %v", q)
			}
			coords := strings.Split(q.Get("bbox"), ",")
			if len(coords) != 4 {
				t.Fatal("invalid bbox")
			}
			numbers := make([]float64, 4)
			for i, v := range coords {
				value, err := strconv.ParseFloat(v, 64)
				if err != nil {
					t.Fatal(err)
				}
				numbers[i] = value
			}
			if math.Abs(numbers[2]-numbers[0]-300000) > .0001 || math.Abs(numbers[3]-numbers[1]-300000) > .0001 {
				t.Fatalf("unbounded radar viewport: %v", numbers)
			}
			return radarTestImageResponse(body), nil
		default:
			t.Fatalf("unexpected radar operation: %v", q)
			return nil, nil
		}
	}))
	got, err := provider.Radar(t.Context(), safetyTestPlace(), now)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !got.ObservedAt.Equal(latest) || !bytes.Equal(got.PNG, body) || got.West >= -71 || got.East <= -71 || got.South >= 42 || got.North <= 42 {
		t.Fatalf("observed frame/bounds not preserved: %+v calls %d", got, calls)
	}
	// Fully transparent data is accepted as an image, not converted into an
	// assertion that the household has no precipitation.
	if len(got.PNG) == 0 {
		t.Fatal("transparent radar image was discarded")
	}
}

func TestRadarUnsupportedCountryAndActualCoverageDoNotFetchImages(t *testing.T) {
	now := safetyTestNow()
	for name, place := range map[string]Place{
		"non US": {Latitude: 43, Longitude: -79, CountryCode: "CA"}, "outside actual coverage": {Latitude: 20, Longitude: -155, CountryCode: "US"}, "outside Mercator": {Latitude: 89, Longitude: -71, CountryCode: "US"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			p := NewRadar(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Query().Get("request") != "GetCapabilities" {
					t.Fatal("unsupported place fetched imagery")
				}
				return safetyTestResponse(200, "text/xml", radarTestCapabilities(now.Add(-time.Minute).Format(time.RFC3339))), nil
			}))
			_, err := p.Radar(t.Context(), place, now)
			safetyKind(t, err, "unsupported")
			want := 0
			if name == "outside actual coverage" {
				want = 1
			}
			if calls != want {
				t.Fatalf("unsupported place made %d requests want %d", calls, want)
			}
		})
	}
}

func TestRadarCapabilitiesRejectInventedFutureExpiredAndMalformedMetadata(t *testing.T) {
	now := safetyTestNow()
	good := radarTestCapabilities(now.Add(-time.Minute).Format(time.RFC3339))
	cases := map[string]string{
		"unknown style": strings.Replace(good, "radar_reflectivity", "different", 1), "wrong layer": strings.Replace(good, "conus_bref_qcd", "other", 1), "wrong namespace": strings.ReplaceAll(good, radarNamespace, "https://untrusted.invalid/"), "missing projection": strings.ReplaceAll(good, "EPSG:3857", "EPSG:4326"),
		"unknown format": strings.ReplaceAll(good, "image/png", "image/jpeg"), "invalid bounds": strings.Replace(good, "<westBoundLongitude>-130", "<westBoundLongitude>180", 1), "DTD": strings.Replace(good, "?><WMS", "?><!DOCTYPE x [<!ENTITY y 'value'>]><WMS", 1),
		"future time": radarTestCapabilities(now.Add(time.Second).Format(time.RFC3339)), "invented interpolation": radarTestCapabilities(now.Add(-time.Hour).Format(time.RFC3339) + "/" + now.Format(time.RFC3339) + "/PT2M"), "missing time": radarTestCapabilities(""), "too many timestamps": radarTestCapabilities(strings.Repeat(now.Add(-time.Minute).Format(time.RFC3339)+",", 90) + now.Format(time.RFC3339)), "too big": strings.Repeat(" ", (128<<10)+1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			calls := 0
			p := NewRadar(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Query().Get("request") != "GetCapabilities" {
					t.Fatal("malformed metadata fetched image")
				}
				return safetyTestResponse(200, "application/xml", body), nil
			}))
			_, err := p.Radar(t.Context(), safetyTestPlace(), now)
			if err == nil {
				t.Fatal("unusable radar timeline accepted")
			}
			if calls != 1 {
				t.Fatal("invalid capabilities triggered extra provider request")
			}
		})
	}
	for _, age := range []time.Duration{30 * time.Minute, 2 * time.Hour} {
		t.Run(fmt.Sprint(age), func(t *testing.T) {
			_, err := parseRadarTimeline([]byte(radarTestCapabilities(now.Add(-age).Format(time.RFC3339))), now)
			safetyKind(t, err, "unavailable")
		})
	}
	// A selected historical composite is never rounded to a nominal ten-minute
	// boundary, and freshness is tied to the actual newest observation.
	timeline, err := parseRadarTimeline([]byte(radarTestCapabilities(now.Add(-29*time.Minute).Format(time.RFC3339))), now)
	if err != nil || now.Sub(timeline.Latest) != 29*time.Minute {
		t.Fatal("bounded recent exact composite lost")
	}
}

func TestRadarRejectsWarningsWrongTypesAndInvalidImageWithoutFallback(t *testing.T) {
	now := safetyTestNow()
	good := radarTestPNG(t, 512, 512)
	for name, respond := range map[string]func() *http.Response{
		"nearest warning": func() *http.Response {
			r := radarTestImageResponse(good)
			r.Header.Set("Warning", `299 GeoServer "nearest value used"`)
			return r
		},
		"wrong content type": func() *http.Response { return safetyTestResponse(200, "text/html", "<html>failure</html>") },
		"wrong geometry":     func() *http.Response { return radarTestImageResponse(radarTestPNG(t, 256, 256)) },
		"corrupt":            func() *http.Response { b := bytes.Clone(good); b[len(b)-1] ^= 1; return radarTestImageResponse(b) },
		"trailing bytes":     func() *http.Response { return radarTestImageResponse(append(bytes.Clone(good), 1)) },
		"not an image":       func() *http.Response { return radarTestImageResponse([]byte("no data")) },
		"oversized":          func() *http.Response { return radarTestImageResponse(make([]byte, (2<<20)+1)) },
		"HTTP failure":       func() *http.Response { return safetyTestResponse(503, "image/png", "") },
		"redirect": func() *http.Response {
			r := safetyTestResponse(302, "text/plain", "")
			r.Header.Set("Location", "https://untrusted.invalid/image")
			return r
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			p := NewRadar(safetyTestRequester(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Query().Get("request") == "GetCapabilities" {
					return safetyTestResponse(200, "application/xml", radarTestCapabilities(now.Add(-time.Minute).Format(time.RFC3339))), nil
				}
				return respond(), nil
			}))
			got, err := p.Radar(t.Context(), safetyTestPlace(), now)
			if err == nil || len(got.PNG) != 0 {
				t.Fatal("unvalidated/substituted imagery published")
			}
			if calls != 2 {
				t.Fatalf("failure retried or followed provider URL: %d calls", calls)
			}
		})
	}
}

func TestRadarPNGRejectsExpandingAncillaryChunksAndBadPixelStream(t *testing.T) {
	good := radarTestPNG(t, 512, 512)
	chunk := func(kind string, data []byte) []byte {
		raw := make([]byte, len(data)+12)
		binary.BigEndian.PutUint32(raw[:4], uint32(len(data)))
		copy(raw[4:8], kind)
		copy(raw[8:], data)
		binary.BigEndian.PutUint32(raw[len(raw)-4:], crc32.ChecksumIEEE(raw[4:len(raw)-4]))
		return raw
	}
	// Compressed text or profiles are never handed to a downstream decoder.
	text := chunk("zTXt", []byte("profile\x00\x00arbitrary compressed metadata"))
	withText := append(bytes.Clone(good[:33]), text...)
	withText = append(withText, good[33:]...)
	if validateRadarPNG(withText) == nil {
		t.Fatal("untrusted expanding metadata accepted")
	}
	corrupt := bytes.Clone(good)
	for offset := 8; offset < len(corrupt); {
		length := int(binary.BigEndian.Uint32(corrupt[offset : offset+4]))
		if string(corrupt[offset+4:offset+8]) == "IDAT" {
			corrupt[offset+8] ^= 255
			binary.BigEndian.PutUint32(corrupt[offset+8+length:offset+12+length], crc32.ChecksumIEEE(corrupt[offset+4:offset+8+length]))
			break
		}
		offset += length + 12
	}
	if validateRadarPNG(corrupt) == nil {
		t.Fatal("CRC-valid corrupted pixels accepted")
	}
}

func TestRadarCancellationRacingMetadataEOFPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := NewRadar(safetyTestRequester(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/xml"}}, Body: safetyCancelBody{cancel}}, nil
	}))
	_, err := p.Radar(ctx, safetyTestPlace(), safetyTestNow())
	if err != context.Canceled {
		t.Fatalf("cancellation replaced by %v", err)
	}
}
