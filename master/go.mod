module wolf-control/master

go 1.27

require (
	wolf-control/protocol v0.0.0
	wolf-control/state v0.0.0
	wolf-control/wol v0.0.0
)

replace (
	wolf-control/protocol => ../protocol
	wolf-control/state => ../state
	wolf-control/wol => ../wol
)
