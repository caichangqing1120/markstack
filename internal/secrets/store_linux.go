package secrets

import (
	"context"
	"errors"
	"time"

	"github.com/godbus/dbus/v5"
)

const secretService = "org.freedesktop.secrets"
const serviceInterface = "org.freedesktop.Secret.Service"
const itemInterface = "org.freedesktop.Secret.Item"
const collectionInterface = "org.freedesktop.Secret.Collection"
const servicePath dbus.ObjectPath = "/org/freedesktop/secrets"

type linuxStore struct{ namespace string }
type serviceSecret struct {
	Session           dbus.ObjectPath
	Parameters, Value []byte
	ContentType       string
}

func newNative(namespace string) Store { return linuxStore{namespace: digest(namespace)} }
func secretServiceError(err error) error {
	var busErr dbus.Error
	if errors.As(err, &busErr) && (busErr.Name == "org.freedesktop.DBus.Error.AccessDenied" || busErr.Name == "org.freedesktop.Secret.Error.Denied") {
		return ErrDenied
	}
	return ErrUnavailable
}
func (store linuxStore) connect() (*dbus.Conn, context.Context, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		cancel()
		return nil, nil, nil, secretServiceError(err)
	}
	return conn, ctx, cancel, nil
}
func (store linuxStore) attributes(key string) map[string]string {
	return map[string]string{"application": "MarkStack", "namespace": store.namespace, "key": digest(key)}
}
func (store linuxStore) find(ctx context.Context, conn *dbus.Conn, key string) (dbus.ObjectPath, bool, error) {
	var unlocked, locked []dbus.ObjectPath
	err := conn.Object(secretService, servicePath).CallWithContext(ctx, serviceInterface+".SearchItems", 0, store.attributes(key)).Store(&unlocked, &locked)
	if err != nil {
		return "", false, secretServiceError(err)
	}
	if len(locked) > 0 {
		return "", false, ErrUnavailable
	}
	if len(unlocked) > 1 {
		return "", false, ErrCorrupt
	}
	if len(unlocked) == 0 {
		return "", false, nil
	}
	return unlocked[0], true, nil
}
func openSecretSession(ctx context.Context, conn *dbus.Conn) (dbus.ObjectPath, error) {
	var output dbus.Variant
	var path dbus.ObjectPath
	err := conn.Object(secretService, servicePath).CallWithContext(ctx, serviceInterface+".OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &path)
	if err != nil {
		return "", secretServiceError(err)
	}
	if !path.IsValid() || path == "/" {
		return "", ErrCorrupt
	}
	return path, nil
}
func closeSecretSession(ctx context.Context, conn *dbus.Conn, path dbus.ObjectPath) {
	_ = conn.Object(secretService, path).CallWithContext(ctx, "org.freedesktop.Secret.Session.Close", 0).Err
}
func (store linuxStore) Get(key string) (string, bool, error) {
	conn, ctx, cancel, err := store.connect()
	if err != nil {
		return "", false, err
	}
	defer cancel()
	defer conn.Close()
	path, ok, err := store.find(ctx, conn, key)
	if err != nil || !ok {
		return "", ok, err
	}
	session, err := openSecretSession(ctx, conn)
	if err != nil {
		return "", false, err
	}
	defer closeSecretSession(ctx, conn, session)
	var result serviceSecret
	if err := conn.Object(secretService, path).CallWithContext(ctx, itemInterface+".GetSecret", 0, session).Store(&result); err != nil {
		return "", false, secretServiceError(err)
	}
	if result.Session != session || len(result.Parameters) != 0 || len(result.Value) > MaxValueBytes {
		return "", false, ErrCorrupt
	}
	return string(result.Value), true, nil
}
func (store linuxStore) Set(key, value string) error {
	if len(value) > MaxValueBytes {
		return ErrTooLarge
	}
	conn, ctx, cancel, err := store.connect()
	if err != nil {
		return err
	}
	defer cancel()
	defer conn.Close()
	path, ok, err := store.find(ctx, conn, key)
	if err != nil {
		return err
	}
	session, err := openSecretSession(ctx, conn)
	if err != nil {
		return err
	}
	defer closeSecretSession(ctx, conn, session)
	secret := serviceSecret{Session: session, Parameters: []byte{}, Value: []byte(value), ContentType: "application/octet-stream"}
	if ok {
		if err := conn.Object(secretService, path).CallWithContext(ctx, itemInterface+".SetSecret", 0, secret).Err; err != nil {
			return secretServiceError(err)
		}
		return nil
	}
	var collection dbus.ObjectPath
	if err := conn.Object(secretService, servicePath).CallWithContext(ctx, serviceInterface+".ReadAlias", 0, "default").Store(&collection); err != nil {
		return secretServiceError(err)
	}
	if collection == "/" || !collection.IsValid() {
		return ErrUnavailable
	}
	var locked bool
	var property dbus.Variant
	err = conn.Object(secretService, collection).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, collectionInterface, "Locked").Store(&property)
	if err != nil || dbus.Store([]any{property.Value()}, &locked) != nil {
		return ErrUnavailable
	}
	if locked {
		return ErrUnavailable
	}
	properties := map[string]dbus.Variant{itemInterface + ".Label": dbus.MakeVariant("MarkStack credential"), itemInterface + ".Attributes": dbus.MakeVariant(store.attributes(key))}
	var created, prompt dbus.ObjectPath
	if err := conn.Object(secretService, collection).CallWithContext(ctx, collectionInterface+".CreateItem", 0, properties, secret, true).Store(&created, &prompt); err != nil {
		return secretServiceError(err)
	}
	if prompt != "/" || created == "/" || !created.IsValid() {
		return ErrUnavailable
	}
	return nil
}
func (store linuxStore) Delete(key string) error {
	conn, ctx, cancel, err := store.connect()
	if err != nil {
		return err
	}
	defer cancel()
	defer conn.Close()
	path, ok, err := store.find(ctx, conn, key)
	if err != nil || !ok {
		return err
	}
	var prompt dbus.ObjectPath
	if err := conn.Object(secretService, path).CallWithContext(ctx, itemInterface+".Delete", 0).Store(&prompt); err != nil {
		return secretServiceError(err)
	}
	if prompt != "/" {
		return ErrUnavailable
	}
	return nil
}
