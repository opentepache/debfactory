package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Retry repite una consulta que no cambia nada (GET) cuando falla por algo
// pasajero: la red, un 408 o un 5xx. Un rechazo por límite de peticiones
// espera a que el cupo se recupere. Cualquier otro error (403, 404, 410…) se
// devuelve sin repetir. Solo la usa el job publish: el detector no espera, se
// detiene y sigue en el ciclo siguiente (FR-021 de la fase 005).
type Retry struct {
	// Waits son las esperas entre intentos: hay len(Waits)+1 intentos.
	Waits []time.Duration
	// MaxRateWait es la espera máxima en total por el límite de peticiones de
	// una consulta; si el cupo tarda más en recuperarse, falla.
	MaxRateWait time.Duration
	// Log, si no es nil, recibe el motivo de cada espera.
	Log func(string)
	// Sleep sustituye la espera en las pruebas.
	Sleep func(ctx context.Context, d time.Duration) error
}

// DefaultRetry: 4 intentos, y hasta algo más de una hora por el límite (el
// cupo de GITHUB_TOKEN, 1000 peticiones por repositorio, se renueva cada hora).
func DefaultRetry(log func(string)) Retry {
	return Retry{Waits: []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second},
		MaxRateWait: 65 * time.Minute, Log: log}
}

// Do ejecuta fn hasta que termine bien, falle sin remedio o agote los intentos.
func (r Retry) Do(ctx context.Context, what string, fn func(ctx context.Context) error) error {
	var rateWaited time.Duration
	for failed := 0; ; {
		err := fn(ctx)
		if err == nil || ctx.Err() != nil {
			return err
		}
		var wait time.Duration
		var rl *RateLimitError
		switch {
		case errors.As(err, &rl):
			// Sin fecha de recuperación, GitHub pide esperar al menos un minuto.
			wait = time.Minute
			if !rl.Reset.IsZero() {
				wait = max(time.Until(rl.Reset), 0) + 5*time.Second
			}
			if rateWaited += wait; rateWaited > r.MaxRateWait {
				return err
			}
		case !transient(err):
			return err
		case failed >= len(r.Waits):
			return fmt.Errorf("%w (tras %d intentos)", err, failed+1)
		default:
			wait = r.Waits[failed]
			failed++
		}
		if r.Log != nil {
			r.Log(fmt.Sprintf("%s: %v; nuevo intento en %s", what, err, wait.Round(time.Second)))
		}
		if err := r.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (r Retry) sleep(ctx context.Context, d time.Duration) error {
	if r.Sleep != nil {
		return r.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// transient indica un error que puede no repetirse: una respuesta 408 o 5xx,
// o uno sin respuesta HTTP (la red, un cuerpo cortado).
func transient(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status == http.StatusRequestTimeout || ae.Status >= 500
	}
	return true
}
