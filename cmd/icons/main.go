// 从站点标志打包两个系统的原生图标。
package main

import (
	"bytes"
	"encoding/binary"
	"github.com/nfnt/resize"
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"image/png"
	"os"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	data, err := os.ReadFile("logo.png")
	check(err)
	logo, err := png.Decode(bytes.NewReader(data))
	check(err)
	icon, err := winres.NewIconFromResizedImage(logo, []int{256, 128, 96, 64, 48, 40, 32, 24, 20, 16})
	check(err)
	var rs winres.ResourceSet
	check(rs.SetIcon(winres.ID(1), icon))
	info := version.Info{FileVersion: [4]uint16{0, 4, 5, 0}, ProductVersion: [4]uint16{0, 4, 5, 0}}
	for key, value := range map[string]string{version.FileDescription: "人民的AI", version.ProductName: "人民的AI", version.CompanyName: "人民的AI", version.FileVersion: "0.4.5", version.ProductVersion: "0.4.5", version.OriginalFilename: "PeopleAI.exe"} {
		check(info.Set(0x804, key, value))
	}
	rs.SetVersionInfo(info)
	for _, arch := range []winres.Arch{winres.ArchAMD64, winres.ArchARM64} {
		f, err := os.Create("logo_windows_" + string(arch) + ".syso")
		check(err)
		check(rs.WriteObject(f, arch))
		check(f.Close())
	}
	icns := []byte("icns\x00\x00\x00\x00")
	for i, typ := range []string{"icp4", "icp5", "icp6", "ic07", "ic08", "ic09", "ic10"} {
		var buf bytes.Buffer
		check(png.Encode(&buf, resize.Resize(16<<i, 0, logo, resize.Lanczos3)))
		icns = append(icns, typ...)
		icns = binary.BigEndian.AppendUint32(icns, uint32(8+buf.Len()))
		icns = append(icns, buf.Bytes()...)
	}
	binary.BigEndian.PutUint32(icns[4:8], uint32(len(icns)))
	check(os.WriteFile("dist/PeopleAI.icns", icns, 0644))
}
