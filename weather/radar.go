package weather

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"hash/crc32"
	"image/png"
	"io"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	radarEndpoint       = "https://opengeo.ncep.noaa.gov/geoserver/conus/conus_bref_qcd/ows"
	radarNamespace      = "http://www.opengis.net/wms"
	radarLayer          = "conus_bref_qcd"
	radarStyle          = "radar_reflectivity"
	radarMercatorExtent = 20037508.342789244
)

// NOAARadar obtains a single exact observed MRMS composite on explicit demand.
// It owns no polling loop, desktop presentation state or per-browser cache.
type NOAARadar struct{ requests *Requester }

func NewRadar(requests *Requester) *NOAARadar {
	if requests == nil {
		requests = NewRequester(nil)
	}
	return &NOAARadar{requests: requests}
}

type radarCoverage struct{ West, South, East, North float64 }
type radarTimeline struct {
	Latest   time.Time
	Coverage radarCoverage
}
type radarXMLLayer struct {
	Name   string
	CRS    []string
	Bounds struct {
		West  *float64 `xml:"westBoundLongitude"`
		East  *float64 `xml:"eastBoundLongitude"`
		South *float64 `xml:"southBoundLatitude"`
		North *float64 `xml:"northBoundLatitude"`
	} `xml:"EX_GeographicBoundingBox"`
	Dimensions []struct {
		Name   string `xml:"name,attr"`
		Units  string `xml:"units,attr"`
		Values string `xml:",chardata"`
	} `xml:"Dimension"`
	Styles []struct{ Name string } `xml:"Style"`
	Layers []radarXMLLayer         `xml:"Layer"`
}

func (n *NOAARadar) Radar(ctx context.Context, place Place, now time.Time) (Radar, error) {
	if !safetyPlaceValid(place) || now.IsZero() {
		return Radar{}, safetyInvalid()
	}
	if place.CountryCode != "US" || place.Latitude < -85 || place.Latitude > 85 {
		return Radar{}, &ProviderError{Kind: "unsupported"}
	}
	q := url.Values{"service": {"WMS"}, "version": {"1.3.0"}, "request": {"GetCapabilities"}}
	raw, _, err := n.requests.Get(ctx, radarEndpoint+"?"+q.Encode(), 128<<10, "application/xml, text/xml")
	if err != nil {
		return Radar{}, err
	}
	timeline, err := parseRadarTimeline(raw, now)
	if err != nil {
		return Radar{}, err
	}
	bounds := timeline.Coverage
	if place.Longitude < bounds.West || place.Longitude > bounds.East || place.Latitude < bounds.South || place.Latitude > bounds.North {
		return Radar{}, &ProviderError{Kind: "unsupported"}
	}
	west, south, east, north := radarProjectedView(place.Latitude, place.Longitude)
	q = url.Values{"service": {"WMS"}, "version": {"1.3.0"}, "request": {"GetMap"}, "layers": {radarLayer}, "styles": {radarStyle}, "crs": {"EPSG:3857"}, "bbox": {radarDecimal(west) + "," + radarDecimal(south) + "," + radarDecimal(east) + "," + radarDecimal(north)}, "width": {"512"}, "height": {"512"}, "format": {"image/png"}, "transparent": {"true"}, "time": {timeline.Latest.Format(time.RFC3339Nano)}}
	image, _, err := n.requests.Get(ctx, radarEndpoint+"?"+q.Encode(), 2<<20, "image/png")
	if err != nil {
		return Radar{}, err
	}
	if err = validateRadarPNG(image); err != nil {
		return Radar{}, err
	}
	if ctx.Err() != nil {
		return Radar{}, ctx.Err()
	}
	lon := func(x float64) float64 { return x / radarMercatorExtent * 180 }
	lat := func(y float64) float64 { return math.Atan(math.Sinh(y/radarMercatorExtent*math.Pi)) * 180 / math.Pi }
	return Radar{ObservedAt: timeline.Latest, West: lon(west), South: lat(south), East: lon(east), North: lat(north), PNG: image}, nil
}

func radarProjectedView(latitude, longitude float64) (west, south, east, north float64) {
	const half = 150000.0
	x := longitude / 180 * radarMercatorExtent
	y := math.Asinh(math.Tan(latitude*math.Pi/180)) / math.Pi * radarMercatorExtent
	x = math.Max(-radarMercatorExtent+half, math.Min(radarMercatorExtent-half, x))
	y = math.Max(-radarMercatorExtent+half, math.Min(radarMercatorExtent-half, y))
	return x - half, y - half, x + half, y + half
}
func radarDecimal(value float64) string { return strconv.FormatFloat(value, 'f', 8, 64) }

// Adapted from A Weather App's MIT-licensed bounded NOAA radar parser. It
// accepts only the documented layer, supplied actual times and geographic
// coverage; it never invents timestamps or accepts XML entity expansion.
func parseRadarTimeline(body []byte, now time.Time) (radarTimeline, error) {
	if now.IsZero() || len(body) == 0 || len(body) > 128<<10 {
		return radarTimeline{}, safetyInvalid()
	}
	decoder := xml.NewDecoder(bytes.NewReader(body))
	depth, nodes, roots := 0, 0, 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return radarTimeline{}, safetyInvalid()
		}
		switch token := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			nodes++
			if depth > 16 || nodes > 4096 || roots > 1 || token.Name.Space != radarNamespace {
				return radarTimeline{}, safetyInvalid()
			}
		case xml.EndElement:
			depth--
		case xml.Directive:
			return radarTimeline{}, safetyInvalid()
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(token)) != "" {
				return radarTimeline{}, safetyInvalid()
			}
		}
	}
	var document struct {
		XMLName    xml.Name `xml:"http://www.opengis.net/wms WMS_Capabilities"`
		Version    string   `xml:"version,attr"`
		Capability struct {
			Request struct {
				GetMap struct {
					Formats []string `xml:"Format"`
				}
			}
			Layer radarXMLLayer
		}
	}
	if depth != 0 || roots != 1 || xml.Unmarshal(body, &document) != nil || document.Version != "1.3.0" || !slices.Contains(document.Capability.Request.GetMap.Formats, "image/png") {
		return radarTimeline{}, safetyInvalid()
	}
	var target *radarXMLLayer
	mercator, matches := false, 0
	var visit func(*radarXMLLayer, bool)
	visit = func(layer *radarXMLLayer, inherited bool) {
		inherited = inherited || slices.Contains(layer.CRS, "EPSG:3857")
		if layer.Name == radarLayer {
			target = layer
			mercator = inherited
			matches++
		}
		for index := range layer.Layers {
			visit(&layer.Layers[index], inherited)
		}
	}
	visit(&document.Capability.Layer, false)
	if matches != 1 || !mercator || target.Bounds.West == nil || target.Bounds.South == nil || target.Bounds.East == nil || target.Bounds.North == nil {
		return radarTimeline{}, safetyInvalid()
	}
	coverage := radarCoverage{*target.Bounds.West, *target.Bounds.South, *target.Bounds.East, *target.Bounds.North}
	if !safetyFinite(coverage.West, -180, 180) || !safetyFinite(coverage.East, -180, 180) || !safetyFinite(coverage.South, -85, 85) || !safetyFinite(coverage.North, -85, 85) || coverage.West >= coverage.East || coverage.South >= coverage.North {
		return radarTimeline{}, safetyInvalid()
	}
	style := false
	for _, candidate := range target.Styles {
		style = style || candidate.Name == radarStyle
	}
	if !style {
		return radarTimeline{}, safetyInvalid()
	}
	value, dimensions := "", 0
	for _, dimension := range target.Dimensions {
		if dimension.Name == "time" {
			if dimension.Units != "ISO8601" {
				return radarTimeline{}, safetyInvalid()
			}
			value = dimension.Values
			dimensions++
		}
	}
	times := strings.Split(strings.TrimSpace(value), ",")
	if dimensions != 1 || value == "" || len(times) > 90 {
		return radarTimeline{}, safetyInvalid()
	}
	result := radarTimeline{Coverage: coverage}
	for _, raw := range times {
		at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
		if err != nil || at.After(now) {
			return radarTimeline{}, safetyInvalid()
		}
		if at.After(result.Latest) {
			result.Latest = at.UTC()
		}
	}
	if result.Latest.IsZero() || now.Sub(result.Latest) >= 30*time.Minute {
		return radarTimeline{}, &ProviderError{Kind: "unavailable"}
	}
	return result, nil
}

// Decode only a 512-square PNG with verified chunk CRCs and bounded native
// chunks. Transparent pixels remain valid data, never evidence of dry weather.
func validateRadarPNG(body []byte) error {
	if len(body) < 8 || len(body) > 2<<20 || !bytes.Equal(body[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return safetyInvalid()
	}
	pixels, ended := false, false
	for offset := 8; offset < len(body); {
		if len(body)-offset < 12 {
			return safetyInvalid()
		}
		length := uint64(binary.BigEndian.Uint32(body[offset : offset+4]))
		if length > uint64(len(body)-offset-12) {
			return safetyInvalid()
		}
		size := int(length)
		kind := string(body[offset+4 : offset+8])
		data := body[offset+8 : offset+8+size]
		if crc32.ChecksumIEEE(body[offset+4:offset+8+size]) != binary.BigEndian.Uint32(body[offset+8+size:offset+12+size]) {
			return safetyInvalid()
		}
		if offset == 8 {
			if kind != "IHDR" || size != 13 || binary.BigEndian.Uint32(data[:4]) != 512 || binary.BigEndian.Uint32(data[4:8]) != 512 || data[8] > 8 {
				return safetyInvalid()
			}
		} else {
			switch kind {
			case "IDAT":
				pixels = true
			case "IEND":
				if !pixels || size != 0 || offset+12 != len(body) {
					return safetyInvalid()
				}
				ended = true
			case "PLTE":
				if pixels || size == 0 || size > 768 || size%3 != 0 {
					return safetyInvalid()
				}
			case "tRNS":
				if pixels || size == 0 || size > 256 {
					return safetyInvalid()
				}
			case "sRGB":
				if pixels || size != 1 {
					return safetyInvalid()
				}
			case "gAMA":
				if pixels || size != 4 {
					return safetyInvalid()
				}
			case "cHRM":
				if pixels || size != 32 {
					return safetyInvalid()
				}
			case "pHYs":
				if pixels || size != 9 {
					return safetyInvalid()
				}
			case "sBIT":
				if pixels || size == 0 || size > 4 {
					return safetyInvalid()
				}
			default:
				return safetyInvalid()
			}
		}
		offset += size + 12
	}
	if !ended {
		return safetyInvalid()
	}
	image, err := png.Decode(bytes.NewReader(body))
	if err != nil || image.Bounds().Dx() != 512 || image.Bounds().Dy() != 512 {
		return safetyInvalid()
	}
	return nil
}
