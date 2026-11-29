// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"fmt"
	"testing"
)

// TestEnhancedVDP1PairPins pins the pair the enhanced software renderer
// draws for every enhanced VDP1 scene at scale shifts 0 to 2 with every
// other enhancement off: the hash of each physical half after the
// scene's frames and the frame change. The equivalence tests hold the
// renderers to each other; this holds the pair itself to its recorded
// contents, so a change that moves both renderers alike shows here.
func TestEnhancedVDP1PairPins(t *testing.T) {
	for _, s := range enhancedVDP1Scenes(t) {
		for shift := uint32(0); shift <= 2; shift++ {
			name := fmt.Sprintf("%s shift %d", s.name, shift)
			t.Run(name, func(t *testing.T) {
				e, _ := enhancedVDP1Drive(t, s.benchVDP1Scene, shift)
				defer e.close()
				var got [2]uint32
				for h := range e.vdp1FB {
					got[h] = fnv1a32(2166136261, e.vdp1FB[h])
				}
				want, ok := enhancedVDP1PairPins[name]
				if !ok {
					t.Errorf("%s: no pair hashes recorded; current: %q: {0x%08X, 0x%08X},", name, name, got[0], got[1])
					return
				}
				for h := range got {
					if got[h] != want[h] {
						t.Errorf("%s: half %d hash 0x%08X, want 0x%08X", name, h, got[h], want[h])
					}
				}
			})
		}
	}
}

// enhancedVDP1PairPins is the recorded hash of each physical half of
// the enhanced pair per scene and scale shift.
var enhancedVDP1PairPins = map[string][2]uint32{
	"normal sprite 8bpp shift 0":                                       {0x1E90530C, 0x38D25791},
	"normal sprite 8bpp shift 1":                                       {0xF215536D, 0x1735F9B5},
	"normal sprite 8bpp shift 2":                                       {0x910FA225, 0xDCF53F85},
	"normal sprite 4bpp CLUT shift 0":                                  {0x0C417272, 0x2092AEA5},
	"normal sprite 4bpp CLUT shift 1":                                  {0x9B3B91BD, 0xFF70C305},
	"normal sprite 4bpp CLUT shift 2":                                  {0xE3DECFA5, 0x58564CC5},
	"normal sprite RGB gouraud shift 0":                                {0xA0079449, 0x427A624A},
	"normal sprite RGB gouraud shift 1":                                {0x6D425086, 0x47674FDA},
	"normal sprite RGB gouraud shift 2":                                {0xC5E6F879, 0x2A86E699},
	"scaled sprite enlarge shift 0":                                    {0x3AB2F8B6, 0x87F20FB5},
	"scaled sprite enlarge shift 1":                                    {0xDD2991C5, 0x85A3A765},
	"scaled sprite enlarge shift 2":                                    {0x3D25F505, 0xB51F5D85},
	"scaled sprite shrink shift 0":                                     {0xC4B300AC, 0x56647FB5},
	"scaled sprite shrink shift 1":                                     {0x4F75756F, 0xB0E3CBD5},
	"scaled sprite shrink shift 2":                                     {0x634DFFCF, 0x417E6105},
	"distorted sprite shift 0":                                         {0xADF91890, 0x7F17A4C3},
	"distorted sprite shift 1":                                         {0x669E1EBC, 0xBDA32E55},
	"distorted sprite shift 2":                                         {0x68A90F6B, 0x25CF774D},
	"distorted sprite strong HSS shift 0":                              {0x3690560C, 0xB2B7860F},
	"distorted sprite strong HSS shift 1":                              {0x66E1E0A6, 0x5A2063E1},
	"distorted sprite strong HSS shift 2":                              {0xA31FADAD, 0x3C294EEA},
	"distorted sprite half-transparent shift 0":                        {0xADF91890, 0xF5EC9DC5},
	"distorted sprite half-transparent shift 1":                        {0x669E1EBC, 0x545C9DC5},
	"distorted sprite half-transparent shift 2":                        {0x1DAAD957, 0xCE1C9DC5},
	"distorted sprite converging half-transparent shift 0":             {0x508A7460, 0xF5EC9DC5},
	"distorted sprite converging half-transparent shift 1":             {0x2BE894FA, 0x545C9DC5},
	"distorted sprite converging half-transparent shift 2":             {0xA00A70E6, 0xCE1C9DC5},
	"polygon shift 0":                                                  {0x043DFE3A, 0xCC30D42F},
	"polygon shift 1":                                                  {0x27DFE84E, 0x70BD12BE},
	"polygon shift 2":                                                  {0x0CC9E862, 0x135F15E2},
	"polygon half-transparent shift 0":                                 {0xF20550F7, 0xF5EC9DC5},
	"polygon half-transparent shift 1":                                 {0x3A1CDC78, 0x545C9DC5},
	"polygon half-transparent shift 2":                                 {0xE13F7A86, 0xCE1C9DC5},
	"polygon mesh shift 0":                                             {0x066CF975, 0x5CBBF7A4},
	"polygon mesh shift 1":                                             {0x6E4A1FA1, 0x051EC651},
	"polygon mesh shift 2":                                             {0x0A49938D, 0x0998074D},
	"polygon gouraud shift 0":                                          {0xDAE0439E, 0xF5126A23},
	"polygon gouraud shift 1":                                          {0x55FCD585, 0xC97D16BD},
	"polygon gouraud shift 2":                                          {0xB7F3CB5E, 0x2DD670AE},
	"polyline and line gouraud shift 0":                                {0x0DE98E81, 0x278B7B38},
	"polyline and line gouraud shift 1":                                {0x08D772B9, 0xEFD40AC1},
	"polyline and line gouraud shift 2":                                {0xB94C91FE, 0x6987734E},
	"mixed shift 0":                                                    {0xBF02D735, 0x8A6066CD},
	"mixed shift 1":                                                    {0xDB156908, 0xE69F0822},
	"mixed shift 2":                                                    {0x66AB6888, 0x453ABFD5},
	"erase full frame shift 0":                                         {0xA9C75FAC, 0xA34C9DC5},
	"erase full frame shift 1":                                         {0x6B200B35, 0x09DC9DC5},
	"erase full frame shift 2":                                         {0x3053AF05, 0xA41C9DC5},
	"half-transparent polygon over the capacity shift 0":               {0x7BD7FE9F, 0xF5EC9DC5},
	"half-transparent polygon over the capacity shift 1":               {0xD0A0E405, 0x545C9DC5},
	"half-transparent polygon over the capacity shift 2":               {0xAC4F1FC5, 0xCE1C9DC5},
	"half-transparent distorted sprite across the display end shift 0": {0x855E7EAA, 0xF5EC9DC5},
	"half-transparent distorted sprite across the display end shift 1": {0x3F3866B8, 0x545C9DC5},
	"half-transparent distorted sprite across the display end shift 2": {0x0D71FB10, 0xCE1C9DC5},
	"half-transparent polygons under frame buffer writes shift 0":      {0xF96F8068, 0xF5EC9DC5},
	"half-transparent polygons under frame buffer writes shift 1":      {0x1705E065, 0x545C9DC5},
	"half-transparent polygons under frame buffer writes shift 2":      {0xC7A50345, 0xCE1C9DC5},
	"mixed with the change's erase shift 0":                            {0x216F66B2, 0x59605DC5},
	"mixed with the change's erase shift 1":                            {0x86D11146, 0x172B9DC5},
	"mixed with the change's erase shift 2":                            {0x214BCC44, 0x81589DC5},
	"half-transparent polygons with the change's erase shift 0":        {0x630F5477, 0x59605DC5},
	"half-transparent polygons with the change's erase shift 1":        {0x0EBFAD79, 0x172B9DC5},
	"half-transparent polygons with the change's erase shift 2":        {0x2C572CF9, 0x81589DC5},
	"distorted sprite with a partial erase shift 0":                    {0xF09F406A, 0x5081CDE7},
	"distorted sprite with a partial erase shift 1":                    {0xFCDB6D42, 0xE06052D2},
	"distorted sprite with a partial erase shift 2":                    {0x9DB10601, 0x966FA059},
	"normal sprites flipped shift 0":                                   {0xAA1E8198, 0x5FA5827D},
	"normal sprites flipped shift 1":                                   {0x57497E5D, 0x415480B5},
	"normal sprites flipped shift 2":                                   {0x3E22B7E5, 0x041B4DC5},
	"normal sprites mesh shift 0":                                      {0x1DC53090, 0x464FEB49},
	"normal sprites mesh shift 1":                                      {0x661A2BCD, 0x58E34FD5},
	"normal sprites mesh shift 2":                                      {0x00AFDBE5, 0x9B63CE85},
	"normal sprites inside the user clip shift 0":                      {0x00371D4D, 0xE09D818C},
	"normal sprites inside the user clip shift 1":                      {0xD37C70E5, 0xA662ECF5},
	"normal sprites inside the user clip shift 2":                      {0xFC487885, 0xF27D7145},
	"normal sprites outside the user clip shift 0":                     {0x4AC91665, 0x1637F6F9},
	"normal sprites outside the user clip shift 1":                     {0xB442737D, 0x90D117F5},
	"normal sprites outside the user clip shift 2":                     {0x05E303A5, 0xEEF62105},
	"normal sprites double interlace even shift 0":                     {0xBC4643FC, 0x72935B79},
	"normal sprites double interlace even shift 1":                     {0xC12ECB9D, 0xA1762B45},
	"normal sprites double interlace even shift 2":                     {0x23CE74A5, 0xF789A605},
	"normal sprites double interlace odd shift 0":                      {0xDCA2F9F0, 0x5013DB4D},
	"normal sprites double interlace odd shift 1":                      {0xF07945AD, 0x9734AE55},
	"normal sprites double interlace odd shift 2":                      {0x787C3625, 0x4AE9BA45},
	"normal sprites 8-bit shift 0":                                     {0x58CE8003, 0x8E4668A5},
	"normal sprites 8-bit shift 1":                                     {0x67163035, 0x8F868AE5},
	"normal sprites 8-bit shift 2":                                     {0xC2B11485, 0x57C21365},
	"normal sprites with a partial erase shift 0":                      {0x3D065DBC, 0xEA68E7F1},
	"normal sprites with a partial erase shift 1":                      {0xCC8DC2ED, 0x345DAE75},
	"normal sprites with a partial erase shift 2":                      {0x7F36B125, 0xC428D685},
	"normal sprites 8-bit with a partial erase shift 0":                {0x7A719B85, 0x5A424491},
	"normal sprites 8-bit with a partial erase shift 1":                {0xC09B739D, 0xCCCE85ED},
	"normal sprites 8-bit with a partial erase shift 2":                {0x96077BA5, 0x8ED034E5},
	"half-transparent normal sprite over sprites shift 0":              {0x08A90ED3, 0xF5EC9DC5},
	"half-transparent normal sprite over sprites shift 1":              {0x726A170D, 0x545C9DC5},
	"half-transparent normal sprite over sprites shift 2":              {0x24126665, 0xCE1C9DC5},
	"distorted sprite CLUT gouraud SPD ECD off HSS shift 0":            {0x84001BFA, 0x1D0492FD},
	"distorted sprite CLUT gouraud SPD ECD off HSS shift 1":            {0xBD6D63F5, 0xCFCD6FC5},
	"distorted sprite CLUT gouraud SPD ECD off HSS shift 2":            {0x58F84B95, 0xDEE0F765},
	"scaled sprite clipped shift 0":                                    {0x7AFC39FF, 0x44BA38C1},
	"scaled sprite clipped shift 1":                                    {0xADC9D255, 0x6D48C3E5},
	"scaled sprite clipped shift 2":                                    {0xF4F28E15, 0xE2703ADD},
	"normal sprite clipped shift 0":                                    {0xDDD2B6F7, 0xD04B6B9F},
	"normal sprite clipped shift 1":                                    {0x9B2E0055, 0x0D5565ED},
	"normal sprite clipped shift 2":                                    {0x9D1885C5, 0xF6CFA225},
	"half luminance shift 0":                                           {0x51BA2AF5, 0x834AA85C},
	"half luminance shift 1":                                           {0x84220415, 0xA30FCB35},
	"half luminance shift 2":                                           {0x102B7544, 0x85541F44},
	"MSB on shift 0":                                                   {0xFBA05EFB, 0x98FC0A46},
	"MSB on shift 1":                                                   {0x901162D6, 0x25B30B6E},
	"MSB on shift 2":                                                   {0x6523ACB6, 0xCCC1B416},
	"distorted sprite half luminance and MSB on shift 0":               {0x5946B782, 0x0174ED3F},
	"distorted sprite half luminance and MSB on shift 1":               {0x2BF73BE0, 0xD4B00040},
	"distorted sprite half luminance and MSB on shift 2":               {0x9CC00EF2, 0x1EA43EA2},
	"scaled sprite half luminance and MSB on shift 0":                  {0xE499B147, 0xC1369C75},
	"scaled sprite half luminance and MSB on shift 1":                  {0x032055A5, 0xC20BDF4D},
	"scaled sprite half luminance and MSB on shift 2":                  {0x86A6B2A5, 0xC79DCFF5},
	"lines half luminance and MSB on shift 0":                          {0x7814BDE2, 0xD402C5AF},
	"lines half luminance and MSB on shift 1":                          {0xBCC0D6F0, 0xD09F8335},
	"lines half luminance and MSB on shift 2":                          {0xFEF2E37D, 0xE0C986D5},
}
