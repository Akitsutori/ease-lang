package desktop

// GLContext is the minimal OS-specific OpenGL context seam ("narrow waist").
// All 2D/3D rendering, PBR shading, shadow mapping, bloom, and preview composition
// should sit above this interface so Windows, Linux, and headless hosts share one implementation.
type GLContext interface {
	LoadProc(name string) uintptr
	MakeCurrent()
	SwapBuffers()
	Close()
}

// AudioSink is the minimal OS-specific PCM output seam ("narrow waist").
// Synthesis and sequencing stay in pure Go above this interface.
type AudioSink interface {
	WritePCM(samples []float32, sampleRate int) error
	Stop()
}
