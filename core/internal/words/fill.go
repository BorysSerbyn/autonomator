package words

var fill = func(text string) string { return text }

func UseFill(f func(string) string) { fill = f }

func Fill(text string) string { return fill(text) }
