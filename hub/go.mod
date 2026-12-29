module kytkin/hub

go 1.27

require (
	kytkin/protocol v0.0.0
	kytkin/servicespec v0.0.0
	kytkin/wol v0.0.0
)

require gopkg.in/yaml.v3 v3.0.1 // indirect

replace kytkin/protocol => ../protocol

replace kytkin/servicespec => ../servicespec

replace kytkin/wol => ../wol
