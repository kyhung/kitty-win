package config

import (
	"strconv"
	"strings"
)

// parseColor parses a kitty.conf color value: #rgb, #rrggbb, #rrggbbaa or a
// CSS/X11 color name. Returns (color, ok). Unknown values are not ok.
func parseColor(val string) (Color, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return Color{}, false
	}
	if strings.HasPrefix(val, "#") {
		return parseHexColor(val[1:])
	}
	if c, ok := namedColors[strings.ToLower(val)]; ok {
		return c, true
	}
	return Color{}, false
}

func parseHexColor(s string) (Color, bool) {
	switch len(s) {
	case 3:
		r, ok1 := hexNibble(s[0])
		g, ok2 := hexNibble(s[1])
		b, ok3 := hexNibble(s[2])
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		return Color{r * 17, g * 17, b * 17}, true
	case 6:
		r, err := strconv.ParseUint(s[0:2], 16, 32)
		if err != nil {
			return Color{}, false
		}
		g, err := strconv.ParseUint(s[2:4], 16, 32)
		if err != nil {
			return Color{}, false
		}
		b, err := strconv.ParseUint(s[4:6], 16, 32)
		if err != nil {
			return Color{}, false
		}
		return Color{uint8(r), uint8(g), uint8(b)}, true
	case 8:
		// #rrggbbaa: alpha is ignored for the stored RGB value
		r, err := strconv.ParseUint(s[0:2], 16, 32)
		if err != nil {
			return Color{}, false
		}
		g, err := strconv.ParseUint(s[2:4], 16, 32)
		if err != nil {
			return Color{}, false
		}
		b, err := strconv.ParseUint(s[4:6], 16, 32)
		if err != nil {
			return Color{}, false
		}
		a, err := strconv.ParseUint(s[6:8], 16, 32)
		if err != nil {
			return Color{}, false
		}
		_ = a
		return Color{uint8(r), uint8(g), uint8(b)}, true
	}
	return Color{}, false
}

func hexNibble(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// defaultANSI256 returns the 256-entry color table kitty ships with: the
// default 16 ANSI colors (definition.py color0..color15 defaults), then the
// 6x6x6 cube (16..231) and the greyscale ramp (232..255), matching
// kitty/colors.c.
func defaultANSI256() [256]Color {
	var t [256]Color
	hexes := [16]string{
		"#000000", "#cc0403", "#19cb00", "#cecb00",
		"#0d73cc", "#cb1ed1", "#0dcdcd", "#dddddd",
		"#767676", "#f2201f", "#23fd00", "#fffd00",
		"#1a8fff", "#fd28ff", "#14ffff", "#ffffff",
	}
	for i, h := range hexes {
		c, _ := parseHexColor(h[1:])
		t[i] = c
	}
	// 6x6x6 cube
	values := [6]uint8{0x00, 0x5f, 0x87, 0xaf, 0xd7, 0xff}
	for i := 0; i < 216; i++ {
		r := values[(i/36)%6]
		g := values[(i/6)%6]
		b := values[i%6]
		t[16+i] = Color{r, g, b}
	}
	// greyscale ramp 232..255
	for i := 0; i < 24; i++ {
		v := uint8(8 + i*10)
		t[232+i] = Color{v, v, v}
	}
	return t
}

// namedColors is a table of the common CSS/X11 color names. At minimum the 16
// basic ANSI names plus the most common extras; unknown names produce a
// warning and keep the default.
var namedColors = map[string]Color{
	"black":             {0, 0, 0},
	"silver":            {192, 192, 192},
	"gray":              {128, 128, 128},
	"grey":              {128, 128, 128},
	"white":             {255, 255, 255},
	"maroon":            {128, 0, 0},
	"red":               {255, 0, 0},
	"purple":            {128, 0, 128},
	"fuchsia":           {255, 0, 255},
	"magenta":           {255, 0, 255},
	"green":             {0, 128, 0},
	"lime":              {0, 255, 0},
	"olive":             {128, 128, 0},
	"yellow":            {255, 255, 0},
	"navy":              {0, 0, 128},
	"blue":              {0, 0, 255},
	"teal":              {0, 128, 128},
	"aqua":              {0, 255, 255},
	"cyan":              {0, 255, 255},
	"orange":            {255, 165, 0},
	"pink":              {255, 192, 203},
	"brown":             {165, 42, 42},
	"gold":              {255, 215, 0},
	"indigo":            {75, 0, 130},
	"violet":            {238, 130, 238},
	"coral":             {255, 127, 80},
	"salmon":            {250, 128, 114},
	"khaki":             {240, 230, 140},
	"crimson":           {220, 20, 60},
	"tomato":            {255, 99, 71},
	"orchid":            {218, 112, 214},
	"plum":              {221, 160, 221},
	"turquoise":         {64, 224, 208},
	"skyblue":           {135, 206, 235},
	"steelblue":         {70, 130, 180},
	"royalblue":         {65, 105, 225},
	"dodgerblue":        {30, 144, 255},
	"deepskyblue":       {0, 191, 255},
	"lightblue":         {173, 216, 230},
	"lightgreen":        {144, 238, 144},
	"lightyellow":       {255, 255, 224},
	"lightgray":         {211, 211, 211},
	"lightgrey":         {211, 211, 211},
	"lightcyan":         {224, 255, 255},
	"lightpink":         {255, 182, 193},
	"darkred":           {139, 0, 0},
	"darkgreen":         {0, 100, 0},
	"darkblue":          {0, 0, 139},
	"darkgray":          {169, 169, 169},
	"darkgrey":          {169, 169, 169},
	"darkcyan":          {0, 139, 139},
	"darkmagenta":       {139, 0, 139},
	"darkorange":        {255, 140, 0},
	"darkslategray":     {47, 79, 79},
	"dimgray":           {105, 105, 105},
	"dimgrey":           {105, 105, 105},
	"slategray":         {112, 128, 144},
	"slateblue":         {106, 90, 205},
	"springgreen":       {0, 255, 127},
	"seagreen":          {46, 139, 87},
	"forestgreen":       {34, 139, 34},
	"mediumseagreen":    {60, 179, 113},
	"mediumspringgreen": {0, 250, 154},
	"mediumturquoise":   {72, 209, 204},
	"midnightblue":      {25, 25, 112},
	"powderblue":        {176, 224, 230},
	"paleturquoise":     {175, 238, 238},
	"palegoldenrod":     {238, 232, 170},
	"lemonchiffon":      {255, 250, 205},
	"lavender":          {230, 230, 250},
	"wheat":             {245, 222, 179},
	"tan":               {210, 180, 140},
	"beige":             {245, 245, 220},
	"ivory":             {255, 255, 240},
	"linen":             {250, 240, 230},
	"mistyrose":         {255, 228, 225},
	"gainsboro":         {220, 220, 220},
	"honeydew":          {240, 255, 240},
	"aliceblue":         {240, 248, 255},
	"azure":             {240, 255, 255},
	"snow":              {255, 250, 250},
	"peachpuff":         {255, 218, 185},
	"moccasin":          {255, 228, 181},
	"navajowhite":       {255, 222, 173},
	"chocolate":         {210, 105, 30},
	"sienna":            {160, 82, 45},
	"saddlebrown":       {139, 69, 19},
	"firebrick":         {178, 34, 34},
	"indianred":         {205, 92, 92},
	"rosybrown":         {188, 143, 143},
	"hotpink":           {255, 105, 180},
	"deeppink":          {255, 20, 147},
	"palevioletred":     {219, 112, 147},
	"mediumvioletred":   {199, 21, 133},
	"mediumorchid":      {186, 85, 211},
	"darkviolet":        {148, 0, 211},
	"darkorchid":        {153, 50, 204},
	"blueviolet":        {138, 43, 226},
	"mediumpurple":      {147, 112, 219},
	"darkslateblue":     {72, 61, 139},
	"ghostwhite":        {248, 248, 255},
	"whitesmoke":        {245, 245, 245},
	"mintcream":         {245, 255, 250},
	"oldlace":           {253, 245, 230},
	"antiquewhite":      {250, 235, 215},
	"blanchedalmond":    {255, 235, 205},
	"bisque":            {255, 228, 196},
	"cornsilk":          {255, 248, 220},
	"papayawhip":        {255, 239, 213},
	"aquamarine":        {127, 255, 212},
	"palegreen":         {152, 251, 152},
	"darkseagreen":      {143, 188, 143},
	"yellowgreen":       {154, 205, 50},
	"olivedrab":         {107, 142, 35},
	"darkolivegreen":    {85, 107, 47},
	"darkkhaki":         {189, 183, 107},
	"goldenrod":         {218, 165, 32},
	"peru":              {205, 133, 63},
	"thistle":           {216, 191, 216},
	"cadetblue":         {95, 158, 160},
	"lightsteelblue":    {176, 196, 222},
	"lightsalmon":       {255, 160, 122},
	"lightskyblue":      {135, 206, 250},
	"lightseagreen":     {32, 178, 170},
	"lightslategray":    {119, 136, 153},
	"darkturquoise":     {0, 206, 209},
	"gray0":             {0, 0, 0},
	"gray10":            {26, 26, 26},
	"gray20":            {51, 51, 51},
	"gray30":            {77, 77, 77},
	"gray40":            {102, 102, 102},
	"gray50":            {128, 128, 128},
	"gray60":            {153, 153, 153},
	"gray70":            {179, 179, 179},
	"gray80":            {204, 204, 204},
	"gray90":            {229, 229, 229},
	"gray100":           {255, 255, 255},
}
