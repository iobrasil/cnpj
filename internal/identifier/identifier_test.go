package identifier

import "testing"

func TestReceitaVectors(t *testing.T) {
	// codigos-cnpj.zip: src/java/TesterCalculo.java and src/typescript/test.ts.
	for _, want := range []string{
		"12ABC34501DE35", "1345C3A5000106", "R55231B3000757", "90021382000122",
		"90024778000123", "90025108000121", "90025255000100", "90024420000109",
		"90024781000147", "04740714000197", "44108058000129", "90024780000100",
		"90024779000178", "00000000000191", "ABCDEFGHIJKL80",
	} {
		mask := want[:2] + "." + want[2:5] + "." + want[5:8] + "/" + want[8:12] + "-" + want[12:]
		for _, raw := range []string{want, mask} {
			got, err := Normalize(raw)
			if err != nil || got != want {
				t.Errorf("Normalize(%q) = %q, %v", raw, got, err)
			}
		}
	}
}

func TestNormalize(t *testing.T) {
	for raw, want := range map[string]string{
		" 12.abc.345/01de-35 ": "12ABC34501DE35",
		"90.024.778/000123":    "90024778000123",
		"00000000000272":       "00000000000272",
	} {
		if got, err := Normalize(raw); err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "R55231B3000700", "90.025.108/000101",
		"90.025.255/0001", "90.024.420/0001A2", "0000000000019L", "ABCDEFGHIJKL81",
		"00000000000000", "00.000.000/0000-00", "0000000000019", "000000000001911",
		"00000000000192", "000000000001P1", "12.ABC.345/01DE-45", "12.ABC.345/01DE-36",
		"12.ABC.345/01DE!35", "12 ABC34501DE35", "12ÁBC34501DE35", "ABCDEFGHIJKL80"} {
		if got, err := Normalize(raw); err == nil || got != "" {
			t.Errorf("aceitou %q", raw)
		}
	}
}
