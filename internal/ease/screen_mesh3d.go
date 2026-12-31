package ease

// Shared 3D vector and camera-space math used by screen:aim, screen:project, and World3D.

type meshVec3 struct {
	x, y, z float64
}

func worldToCamera(p, camPos meshVec3, cy, sy, cp, sp, cr, sr float64) meshVec3 {
	dx := p.x - camPos.x
	dy := p.y - camPos.y
	dz := p.z - camPos.z

	// Yaw around Y axis
	x1 := dx*cy - dz*sy
	z1 := dx*sy + dz*cy
	y1 := dy

	// Pitch around X axis (inverse: R_x(-pitch))
	y2 := y1*cp + z1*sp
	z2 := -y1*sp + z1*cp
	x2 := x1

	// Roll around Z axis (inverse: R_z(-roll))
	x3 := x2*cr + y2*sr
	y3 := -x2*sr + y2*cr
	return meshVec3{x3, y3, z2}
}
