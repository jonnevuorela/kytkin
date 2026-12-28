module kytkin/master

go 1.27

require (
	kytkin/protocol v0.0.0
	kytkin/state v0.0.0
	kytkin/wol v0.0.0
)

replace (
	kytkin/protocol => ../protocol
	kytkin/state => ../state
	kytkin/wol => ../wol
)
