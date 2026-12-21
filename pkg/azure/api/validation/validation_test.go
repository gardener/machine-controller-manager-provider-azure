// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"encoding/base64"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute/v5"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
	gomegatypes "github.com/onsi/gomega/types"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/utils/pointer"
	"k8s.io/utils/ptr"

	"github.com/gardener/machine-controller-manager-provider-azure/pkg/azure/api"
	"github.com/gardener/machine-controller-manager-provider-azure/pkg/azure/utils"
)

func TestValidateProviderSecret(t *testing.T) {
	const (
		/*
			Trivia: On posix shell you can use the following to generate uuid and random alphanumeric strings:
				* To generate uuid use: `uuidgen | awk '{print tolower($0)}'`
			    * To generate random string using allowed characters and specified length use: `cat /dev/urandom | LC_ALL=C tr -dc 'a-zA-Z0-9~' | fold -w 50 | head -n 1`
		*/
		testClientID                  = "c9f8e78f-eba7-4d2d-97fe-ea4679dbbe63"
		testClientSecret              = "to6D2mXsZ~lNJsUi0H5lZsRgrh7FlWMTXdTfeKaMO8fCbKmUYE"
		testWorkloadIdentityTokenFile = "/tmp/test/token"
		testSubscriptionID            = "8edcc1ad-04bc-419c-ad63-1a989956d466"
		testTenantID                  = "010bd0ff-5eae-446e-aea9-c1eac72e9c77"
		testUserData                  = "May the force be with you"
	)

	table := []struct {
		description               string
		clientID                  string
		clientSecret              string
		workloadIdentityTokenFile string
		subscriptionID            string
		tenantID                  string
		testUserData              string
		expectedErrors            int
		matcher                   gomegatypes.GomegaMatcher
	}{
		{
			"should forbid empty clientID",
			"", testClientSecret, "", testSubscriptionID, testTenantID, testUserData, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientID")}))),
		},
		// just testing one field with spaces. handling for spaces for all required fields is done the same way.
		{"should forbid clientID when it only has spaces",
			"  ", testClientSecret, "", testSubscriptionID, testTenantID, testUserData, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientID")}))),
		},
		{"should forbid empty clientSecret and workloadIdentityTokenFile",
			testClientID, "", "", testSubscriptionID, testTenantID, testUserData, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientSecret")}))),
		},
		{"should forbid setting both clientSecret and workloadIdentityTokenFile",
			testClientID, testClientSecret, testWorkloadIdentityTokenFile, testSubscriptionID, testTenantID, testUserData, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientSecret")}))),
		},
		{"should forbid empty subscriptionID",
			testClientID, testClientSecret, "", "", testTenantID, testUserData, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.subscriptionID")}))),
		},
		{"should forbid empty tenantID",
			testClientID, testClientSecret, "", testSubscriptionID, "", testUserData, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.tenantID")}))),
		},
		{
			"should forbid empty userData",
			testClientID, testClientSecret, "", testSubscriptionID, testTenantID, "", 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.userData")}))),
		},
		{"should forbid empty clientID and tenantID",
			"", testClientSecret, "", testSubscriptionID, "", testUserData, 2,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientID")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.tenantID")})),
			),
		},
		{"should forbid when all required fields are absent",
			"", "", "", "", "", "", 5,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientID")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.clientSecret")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.subscriptionID")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.tenantID")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("data.userData")})),
			),
		},
		{"should succeed when all required fields are present (w/o workloadIdentityTokenFile)", testClientID, testClientSecret, "", testSubscriptionID, testTenantID, testUserData, 0, nil},
		{"should succeed when all required fields are present (w/o clientSecret)", testClientID, "", testWorkloadIdentityTokenFile, testSubscriptionID, testTenantID, testUserData, 0, nil},
	}

	g := NewWithT(t)
	for _, entry := range table {
		t.Run(entry.description, func(_ *testing.T) {
			secret := createSecret(entry.clientID, entry.clientSecret, entry.workloadIdentityTokenFile, entry.subscriptionID, entry.tenantID, entry.testUserData)
			errList := ValidateProviderSecret(secret)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateSubnetInfo(t *testing.T) {
	const (
		testSubnetName = "test-control-ns-nodes"
		testVnetName   = "test-control-ns"
	)

	fldPath := field.NewPath("providerSpec", "subnetInfo")

	table := []struct {
		description    string
		vnetName       string
		subnetName     string
		expectedErrors int
		matcher        gomegatypes.GomegaMatcher
	}{
		{"should forbid empty vnetName",
			"", testSubnetName, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.subnetInfo.vnetName")}))),
		},
		{"should forbid empty subnetName",
			testVnetName, "", 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.subnetInfo.subnetName")}))),
		},
		{"should forbid empty subnetName and vnetName",
			"", "", 2,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.subnetInfo.vnetName")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.subnetInfo.subnetName")})),
			),
		},
		{"should succeed when vnetName and subnetName are present", testVnetName, testSubnetName, 0, nil},
	}
	g := NewWithT(t)
	for _, entry := range table {
		t.Run(entry.description, func(_ *testing.T) {
			subnetInfo := api.AzureSubnetInfo{
				VnetName:   entry.vnetName,
				SubnetName: entry.subnetName,
			}
			errList := validateSubnetInfo(subnetInfo, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}

}

func TestValidateHardwareProfile(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.hardwareProfile")
	hwProfile := api.AzureHardwareProfile{}
	g := NewWithT(t)
	errList := validateHardwareProfile(hwProfile, fldPath)
	g.Expect(len(errList)).To(Equal(1))
	g.Expect(errList).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.hardwareProfile.vmSize")}))))
}

func TestValidateStorageProfile(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.storageProfile")
	storageProfile := api.AzureStorageProfile{
		ImageReference: api.AzureImageReference{URN: ptr.To("publisher:offer:sku:version")},
		OsDisk: api.AzureOSDisk{
			DiskSizeGB:   20,
			CreateOption: "FromImage",
		},
	}

	g := NewWithT(t)
	storageProfile.DiskControllerType = "NVMe"
	g.Expect(validateStorageProfile(storageProfile, fldPath)).To(BeEmpty())

	storageProfile.DiskControllerType = "SCSI"
	g.Expect(validateStorageProfile(storageProfile, fldPath)).To(BeEmpty())

	storageProfile.DiskControllerType = ""
	g.Expect(validateStorageProfile(storageProfile, fldPath)).To(BeEmpty())

	storageProfile.DiskControllerType = "unknown"
	g.Expect(validateStorageProfile(storageProfile, fldPath)).To(ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeNotSupported), "Field": Equal("providerSpec.properties.storageProfile.diskControllerType")}))))
}

func TestValidateOSDisk(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.storageProfile.osDisk")
	table := []struct {
		description    string
		osDisk         api.AzureOSDisk
		expectedErrors int
		matcher        gomegatypes.GomegaMatcher
	}{
		{
			"should forbid empty createOption",
			api.AzureOSDisk{Name: "osdisk-0", DiskSizeGB: 20, CreateOption: ""}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.osDisk.createOption")}))),
		},
		{
			"should forbid zero osDisk size",
			api.AzureOSDisk{Name: "osdisk-0", DiskSizeGB: 0, CreateOption: "Create"}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.storageProfile.osDisk.diskSizeGB")}))),
		},
		{
			"should forbid negative osDisk size",
			api.AzureOSDisk{Name: "osdisk-0", DiskSizeGB: -10, CreateOption: "Create"}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.storageProfile.osDisk.diskSizeGB")}))),
		},
		{
			"should allow osDisk with security profile",
			api.AzureOSDisk{
				Name: "osdisk-0",
				ManagedDisk: api.AzureManagedDiskParameters{
					SecurityProfile: &api.AzureDiskSecurityProfile{
						SecurityEncryptionType: ptr.To(string(armcompute.SecurityEncryptionTypesDiskWithVMGuestState)),
					},
				},
				DiskSizeGB:   20,
				CreateOption: "Create",
			}, 0,
			nil,
		},
		{
			"should forbid osDisk with false security profile",
			api.AzureOSDisk{
				Name: "osdisk-0",
				ManagedDisk: api.AzureManagedDiskParameters{
					SecurityProfile: &api.AzureDiskSecurityProfile{
						SecurityEncryptionType: ptr.To("foo"),
					},
				},
				DiskSizeGB:   20,
				CreateOption: "Create",
			}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeNotSupported), "Field": Equal("providerSpec.properties.storageProfile.osDisk.securityEncryptionType")}))),
		},
	}

	g := NewWithT(t)
	for _, entry := range table {
		t.Run(entry.description, func(_ *testing.T) {
			errList := validateOSDisk(entry.osDisk, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateOSProfile(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.osProfile")
	// AdminUserName is the only mandatory field and tests are only written to assert that.
	table := []struct {
		description    string
		adminUserName  string
		expectedErrors int
		matcher        gomegatypes.GomegaMatcher
	}{
		{
			"should forbid empty adminUserName", "", 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.osProfile.adminUsername")}))),
		},
		{
			"should succeed when adminUserName is non-empty", "test-admin-user", 0, nil,
		},
	}

	g := NewWithT(t)
	for _, entry := range table {
		t.Run(entry.description, func(_ *testing.T) {
			osProfile := api.AzureOSProfile{
				ComputerName:  "bingo",
				AdminUsername: entry.adminUserName,
				LinuxConfiguration: api.AzureLinuxConfiguration{
					DisablePasswordAuthentication: true,
					SSH:                           api.AzureSSHConfiguration{},
				},
			}
			errList := validateOSProfile(osProfile, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateDataDisks(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.storageProfile.dataDisks")
	table := []struct {
		description    string
		disks          []api.AzureDataDisk
		expectedErrors int
		matcher        gomegatypes.GomegaMatcher
	}{
		{"should forbid empty storageAccountType",
			[]api.AzureDataDisk{{Name: "disk-1", Lun: 0, StorageAccountType: "", DiskSizeGB: 10}}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.dataDisks.storageAccountType")}))),
		},
		{"should forbid negative diskSize and empty storageAccountType",
			[]api.AzureDataDisk{{Name: "disk-1", Lun: 0, StorageAccountType: "", DiskSizeGB: -10}}, 2,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.dataDisks.storageAccountType")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.storageProfile.dataDisks.diskSizeGB")})),
			),
		},
		{"should forbid duplicate Lun",
			[]api.AzureDataDisk{
				{Name: "disk-1", Lun: 0, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 10},
				{Name: "disk-2", Lun: 1, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 10},
				{Name: "disk-3", Lun: 0, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 10},
				{Name: "disk-4", Lun: 2, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 10},
				{Name: "disk-5", Lun: 1, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 10},
			}, 2,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.storageProfile.dataDisks.lun")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.storageProfile.dataDisks.lun")})),
			),
		},
		{"should succeed with non-duplicate lun, valid diskSize and non-empty storageAccountType",
			[]api.AzureDataDisk{
				{Name: "disk-1", Lun: 0, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 10},
				{Name: "disk-2", Lun: 1, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 30},
				{Name: "disk-3", Lun: 2, StorageAccountType: "StandardSSD_LRS", DiskSizeGB: 50},
			}, 0, nil,
		},
	}

	g := NewWithT(t)
	for _, entry := range table {
		t.Run(entry.description, func(_ *testing.T) {
			errList := validateDataDisks(entry.disks, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateAvailabilityAndScalingConfig(t *testing.T) {
	var (
		testAvailabilitySet = api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/availabilitySets/availability-set-1"}
		testVMScaleSet      = api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/virtualMachineScaleSets/vm-scale-set-1"}
	)
	fldPath := field.NewPath("providerSpec.properties")

	table := []struct {
		description     string
		zone            *int
		availabilitySet *api.AzureSubResource
		vmScaleSet      *api.AzureSubResource
		expectedErrors  int
		matcher         gomegatypes.GomegaMatcher
	}{
		{"should forbid zone, availabilitySet and virtualMachineScaleSet all to be set",
			pointer.Int(1), &testAvailabilitySet, &testVMScaleSet, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.zone|.availabilitySet|.virtualMachineScaleSet")}))),
		},
		{"should forbid setting availabilitySet when zone is set",
			pointer.Int(1), &testAvailabilitySet, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.zone|.availabilitySet|.virtualMachineScaleSet")}))),
		},
		{"should forbid setting virtualMachineScaleSet when zone is set",
			pointer.Int(1), nil, &testVMScaleSet, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.zone|.availabilitySet|.virtualMachineScaleSet")}))),
		},
		{"should forbid setting both virtualMachineScaleSet and availabilitySet when zone is not set",
			nil, &testAvailabilitySet, &testVMScaleSet, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.zone|.availabilitySet|.virtualMachineScaleSet")}))),
		},
		{"should allow only setting of availabilitySet", nil, &testAvailabilitySet, nil, 0, nil},
		{"should allow only setting of zone", pointer.Int(1), nil, nil, 0, nil},
		{"should allow only setting of virtualMachineScaleSet", nil, nil, &testVMScaleSet, 0, nil},
		{"should reject availabilitySet with invalid resource ID", nil, &api.AzureSubResource{ID: "availability-set-1"}, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.availabilitySet.id"), "Detail": Equal("must be a valid Azure resource ID: invalid resource ID: resource id 'availability-set-1' must start with '/'")}))),
		},
		{"should reject availabilitySet with non-printable characters", nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/availabilitySets/as-1\n"}, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.availabilitySet.id"), "Detail": Equal("must contain only printable characters")}))),
		},
		{"should reject availabilitySet with resource ID of a different type", nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/virtualMachineScaleSets/vmss-1"}, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.availabilitySet.id"), "Detail": Equal("provided resource ID must be of type 'availabilitySets', got 'virtualMachineScaleSets'")}))),
		},
		{"should reject availabilitySet with resource ID of a child resource", nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/availabilitySets/as-1/children/child-1"}, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.availabilitySet.id"), "Detail": Equal("provided resource ID must be of type 'availabilitySets', got 'availabilitySets/children'")}))),
		},
		{"should accept availabilitySet resource type case-insensitively", nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/AVAILABILITYSETS/as-1"}, nil, 0, nil,
		},
		{"should report both invalid availabilitySet ID and conflict with zone", pointer.Int(1), &api.AzureSubResource{ID: "availability-set-1"}, nil, 2,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.availabilitySet.id")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.zone|.availabilitySet|.virtualMachineScaleSet")})),
			),
		},
		{"should reject virtualMachineScaleSet with invalid resource ID", nil, nil, &api.AzureSubResource{ID: "vm-scale-set-1"}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.virtualMachineScaleSet.id"), "Detail": Equal("must be a valid Azure resource ID: invalid resource ID: resource id 'vm-scale-set-1' must start with '/'")}))),
		},
		{"should reject virtualMachineScaleSet with non-printable characters", nil, nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/virtualMachineScaleSets/vmss-1\n"}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.virtualMachineScaleSet.id"), "Detail": Equal("must contain only printable characters")}))),
		},
		{"should reject virtualMachineScaleSet with resource ID of a different type", nil, nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/availabilitySets/as-1"}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.virtualMachineScaleSet.id"), "Detail": Equal("provided resource ID must be of type 'virtualMachineScaleSets', got 'availabilitySets'")}))),
		},
		{"should reject virtualMachineScaleSet with resource ID of a child resource", nil, nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/virtualMachineScaleSets/vmss-1/virtualMachines/0"}, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.virtualMachineScaleSet.id"), "Detail": Equal("provided resource ID must be of type 'virtualMachineScaleSets', got 'virtualMachineScaleSets/virtualMachines'")}))),
		},
		{"should accept virtualMachineScaleSet resource type case-insensitively", nil, nil,
			&api.AzureSubResource{ID: "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/VIRTUALMACHINESCALESETS/vmss-1"}, 0, nil,
		},
		{"should report both invalid virtualMachineScaleSet ID and conflict with zone", pointer.Int(1), nil, &api.AzureSubResource{ID: "vm-scale-set-1"}, 2,
			ConsistOf(
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.virtualMachineScaleSet.id")})),
				PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.zone|.availabilitySet|.virtualMachineScaleSet")})),
			),
		},
	}

	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			g := NewWithT(t)
			vmProperties := api.AzureVirtualMachineProperties{
				AvailabilitySet:        entry.availabilitySet,
				Zone:                   entry.zone,
				VirtualMachineScaleSet: entry.vmScaleSet,
			}
			errList := validateAvailabilityAndScalingConfig(vmProperties, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateIdentityID(t *testing.T) {
	const testIdentityID = "/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.ManagedIdentity/userAssignedIdentities/identity-1"
	fldPath := field.NewPath("providerSpec.properties.identityID")

	table := []struct {
		description    string
		identityID     *string
		expectedErrors int
		matcher        gomegatypes.GomegaMatcher
	}{
		{"should allow identityID to be unset", nil, 0, nil},
		{"should allow identityID to be empty", ptr.To(""), 0, nil},
		{"should allow a valid user assigned identity ID", ptr.To(testIdentityID), 0, nil},
		{"should accept identityID resource type case-insensitively",
			ptr.To("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.ManagedIdentity/USERASSIGNEDIDENTITIES/identity-1"), 0, nil,
		},
		{"should reject identityID with invalid resource ID", ptr.To("identity-1"), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.identityID"), "Detail": Equal("must be a valid Azure resource ID: invalid resource ID: resource id 'identity-1' must start with '/'")}))),
		},
		{"should reject identityID with non-printable characters", ptr.To(testIdentityID + "\n"), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.identityID"), "Detail": Equal("must contain only printable characters")}))),
		},
		{"should reject identityID with resource ID of a different type",
			ptr.To("/subscriptions/sub-1/resourceGroups/rg-1/providers/Microsoft.Compute/virtualMachines/vm-1"), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.identityID"), "Detail": Equal("provided resource ID must be of type 'userAssignedIdentities', got 'virtualMachines'")}))),
		},
		{"should reject identityID with resource ID of a child resource",
			ptr.To(testIdentityID + "/federatedIdentityCredentials/cred-1"), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.identityID"), "Detail": Equal("provided resource ID must be of type 'userAssignedIdentities', got 'userAssignedIdentities/federatedIdentityCredentials'")}))),
		},
	}

	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			g := NewWithT(t)
			errList := validateIdentityID(entry.identityID, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateStorageImageRef(t *testing.T) {
	const (
		testImageID                 = "storage-image-ID-test-1"
		testURN                     = "sap:gardenlinux:greatest:934.8.0"
		testSharedGalleryImageID    = "shared-gallery-image-ID-test-1"
		testCommunityGalleryImageID = "community-gallery-image-ID-test-1"
	)

	fldPath := field.NewPath("providerSpec.properties.storageProfile.imageReference")

	table := []struct {
		description             string
		id                      string
		urn                     *string
		sharedGalleryImageID    *string
		communityGalleryImageID *string
		expectedErrors          int
		matcher                 gomegatypes.GomegaMatcher
	}{
		{"should forbid setting of id, urn, communityGalleryImageID and sharedGalleryImageID",
			testImageID, pointer.String(testURN), pointer.String(testSharedGalleryImageID), pointer.String(testCommunityGalleryImageID), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of urn and id",
			testImageID, pointer.String(testURN), nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of communityGalleryImageID and id",
			testImageID, nil, nil, pointer.String(testCommunityGalleryImageID), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of sharedGalleryImageID and id",
			testImageID, nil, pointer.String(testSharedGalleryImageID), nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of id, urn and communityGalleryImageID",
			testImageID, pointer.String(testURN), nil, pointer.String(testCommunityGalleryImageID), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of id, urn and sharedGalleryImageID",
			testImageID, pointer.String(testURN), pointer.String(testSharedGalleryImageID), nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of communityGalleryImageID and sharedGalleryImageID",
			"", nil, pointer.String(testSharedGalleryImageID), pointer.String(testCommunityGalleryImageID), 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid setting of none of id, urn, communityGalleryImageID or sharedGalleryImageID",
			"", nil, nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeForbidden), "Field": Equal("providerSpec.properties.storageProfile.imageReference.id|.urn|.communityGalleryImageID|.sharedGalleryImageID")}))),
		},
		{"should forbid invalid urn having less than 4 parts",
			"", pointer.String("sap:gardenlinux:greatest"), nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.properties.storageProfile.imageReference.urn")}))),
		},
		{"should forbid invalid urn with missing publisher",
			"", pointer.String(":gardenlinux:greatest:934.8.0"), nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.imageReference.urn")}))),
		},
		{"should forbid invalid urn with missing offer",
			"", pointer.String("sap::greatest:934.8.0"), nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.imageReference.urn")}))),
		},
		{"should forbid invalid urn with missing sku",
			"", pointer.String("sap:gardenlinux::934.8.0"), nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.imageReference.urn")}))),
		},
		{"should forbid invalid urn with missing version",
			"", pointer.String("sap:gardenlinux:greatest:"), nil, nil, 1,
			ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.properties.storageProfile.imageReference.urn")}))),
		},
		{"should allow only id to be set", testImageID, nil, nil, nil, 0, nil},
		{"should allow only urn to be set", "", pointer.String(testURN), nil, nil, 0, nil},
		{"should allow only communityGalleryImageID to be set", "", nil, nil, pointer.String(testCommunityGalleryImageID), 0, nil},
		{"should allow only sharedGalleryImageID to be set", "", nil, pointer.String(testSharedGalleryImageID), nil, 0, nil},
	}

	g := NewWithT(t)
	for _, entry := range table {
		t.Run(entry.description, func(_ *testing.T) {
			storageImageRef := api.AzureImageReference{
				ID:                      entry.id,
				URN:                     entry.urn,
				CommunityGalleryImageID: entry.communityGalleryImageID,
				SharedGalleryImageID:    entry.sharedGalleryImageID,
			}
			errList := validateStorageImageRef(storageImageRef, fldPath)
			g.Expect(len(errList)).To(Equal(entry.expectedErrors))
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			}
		})
	}
}

func TestValidateCloudConfiguration(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.cloudConfiguration")
	table := []struct {
		description        string
		cloudConfiguration *api.CloudConfiguration
		matcher            gomegatypes.GomegaMatcher
	}{
		{description: "No cloud configuration set"},
		{description: "cloud configuration is set to AzureGov", cloudConfiguration: &api.CloudConfiguration{Name: api.CloudNameGov}},
		{description: "cloud configuration is set to AzureChina", cloudConfiguration: &api.CloudConfiguration{Name: api.CloudNameChina}},
		{description: "cloud configuration is set to AzurePublic", cloudConfiguration: &api.CloudConfiguration{Name: api.CloudNamePublic}},
		{
			description:        "cloud configuration is set to an unsupported name",
			cloudConfiguration: &api.CloudConfiguration{Name: "foo"},
			matcher:            ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeNotSupported), "Field": Equal("providerSpec.properties.cloudConfiguration.name")}))),
		},
	}
	g := NewWithT(t)
	t.Parallel()
	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			t.Parallel()
			errList := validateCloudConfiguration(entry.cloudConfiguration, fldPath)
			if entry.matcher != nil {
				g.Expect(errList).To(entry.matcher)
			} else {
				g.Expect(len(errList)).To(BeZero())
			}
		})
	}
}

func TestValidateSecurityProfile(t *testing.T) {
	fldPath := field.NewPath("providerSpec.properties.securityProfile")
	table := []struct {
		secProf        *api.AzureSecurityProfile
		expectedErrors int
		matcher        gomegatypes.GomegaMatcher
	}{
		{
			secProf: nil,
		},
		{
			secProf: &api.AzureSecurityProfile{
				SecurityType: ptr.To("foo"),
			},
			expectedErrors: 1,
			matcher:        ConsistOf(PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeNotSupported), "Field": Equal("providerSpec.properties.securityProfile.securityType")}))),
		},
		{
			secProf: &api.AzureSecurityProfile{
				SecurityType: to.Ptr(string(armcompute.SecurityTypesConfidentialVM)),
			},
		},
	}

	g := NewWithT(t)
	for _, entry := range table {
		errList := validateSecurityProfile(entry.secProf, fldPath)
		g.Expect(errList).To(HaveLen(entry.expectedErrors))
		if entry.matcher != nil {
			g.Expect(errList).To(entry.matcher)
		}
	}
}

func TestValidateTags(t *testing.T) {
	fldPath := field.NewPath("providerSpec.tags")
	tags := map[string]string{
		"Name":                                             "shootns",
		"worker.gardener.cloud_pool":                       "worker-pool-0",
		"worker.garden.sapcloud.io_group":                  "worker-pool-0",
		"worker.gardener.cloud_cri-name":                   "containerd",
		"worker.gardener.cloud_system-components":          "true",
		"networking.gardener.cloud_node-local-dns-enabled": "true",
	}
	g := NewWithT(t)
	errList := validateTags(tags, fldPath)
	g.Expect(len(errList)).To(Equal(2))
	g.Expect(errList).To(ConsistOf(
		PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.tags.kubernetes.io-cluster-")})),
		PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeRequired), "Field": Equal("providerSpec.tags.kubernetes.io-role-")})),
	))
}

func TestCapacityReservationConfig(t *testing.T) {
	fldPath := field.NewPath("providerSpec.capacityReservation")

	// invalid resource group IDs should fail validation
	testConfig := &api.CapacityReservation{CapacityReservationGroupID: ptr.To("Foo/bar/baz")}
	g := NewWithT(t)
	errList := validateCapacityReservationConfig(testConfig, fldPath)
	g.Expect(len(errList)).To(Equal(1))
	g.Expect(errList).To(ConsistOf(
		PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.capacityReservation.capacityReservationGroupID")})),
	))

	// IDs for other resource types should fail validation
	testConfig = &api.CapacityReservation{CapacityReservationGroupID: ptr.To("/subscriptions/foo/resourceGroups/bar/providers/Microsoft.Compute/FooResource/foobar")}
	errList = validateCapacityReservationConfig(testConfig, fldPath)
	g.Expect(len(errList)).To(Equal(1))
	g.Expect(errList).To(ConsistOf(
		PointTo(MatchFields(IgnoreExtras, Fields{"Type": Equal(field.ErrorTypeInvalid), "Field": Equal("providerSpec.capacityReservation.capacityReservationGroupID")})),
	))

	// Valid ID should work
	testConfig = &api.CapacityReservation{CapacityReservationGroupID: ptr.To("/subscriptions/foo/resourceGroups/bar/providers/Microsoft.Compute/CapacityReservationGroups/foobar")}
	errList = validateCapacityReservationConfig(testConfig, fldPath)
	g.Expect(errList).To(BeEmpty())
}

func TestCharsetValidation(t *testing.T) {
	const control = "bad\nvalue"

	fldPath := field.NewPath("providerSpec")

	table := []struct {
		description string
		errList     func() field.ErrorList
		field       string
	}{
		{
			"should forbid control character in location",
			func() field.ErrorList {
				return ValidateProviderSpec(api.AzureProviderSpec{
					Location:      control,
					ResourceGroup: "rg",
					SubnetInfo:    api.AzureSubnetInfo{VnetName: "vnet", SubnetName: "subnet"},
				})
			},
			"providerSpec.location",
		},
		{
			"should forbid control character in resourceGroup",
			func() field.ErrorList {
				return ValidateProviderSpec(api.AzureProviderSpec{
					Location:      "westeurope",
					ResourceGroup: control,
					SubnetInfo:    api.AzureSubnetInfo{VnetName: "vnet", SubnetName: "subnet"},
				})
			},
			"providerSpec.resourceGroup",
		},
		{
			"should forbid control character in subnetInfo.vnetName",
			func() field.ErrorList {
				return validateSubnetInfo(api.AzureSubnetInfo{VnetName: control, SubnetName: "subnet"}, fldPath.Child("subnetInfo"))
			},
			"providerSpec.subnetInfo.vnetName",
		},
		{
			"should forbid control character in subnetInfo.subnetName",
			func() field.ErrorList {
				return validateSubnetInfo(api.AzureSubnetInfo{VnetName: "vnet", SubnetName: control}, fldPath.Child("subnetInfo"))
			},
			"providerSpec.subnetInfo.subnetName",
		},
		{
			"should forbid control character in subnetInfo.vnetResourceGroup",
			func() field.ErrorList {
				return validateSubnetInfo(api.AzureSubnetInfo{VnetName: "vnet", SubnetName: "subnet", VnetResourceGroup: ptr.To(control)}, fldPath.Child("subnetInfo"))
			},
			"providerSpec.subnetInfo.vnetResourceGroup",
		},
		{
			"should forbid control character in vmSize",
			func() field.ErrorList {
				return validateHardwareProfile(api.AzureHardwareProfile{VMSize: control}, fldPath.Child("hardwareProfile"))
			},
			"providerSpec.hardwareProfile.vmSize",
		},
		{
			"should forbid control character in adminUsername",
			func() field.ErrorList {
				return validateOSProfile(api.AzureOSProfile{AdminUsername: control}, fldPath.Child("osProfile"))
			},
			"providerSpec.osProfile.adminUsername",
		},
		{
			"should forbid control character in imageReference.id",
			func() field.ErrorList {
				return validateStorageImageRef(api.AzureImageReference{ID: control}, fldPath.Child("imageReference"))
			},
			"providerSpec.imageReference.id",
		},
		{
			"should forbid control character in imageReference.communityGalleryImageID",
			func() field.ErrorList {
				return validateStorageImageRef(api.AzureImageReference{CommunityGalleryImageID: ptr.To(control)}, fldPath.Child("imageReference"))
			},
			"providerSpec.imageReference.communityGalleryImageID",
		},
		{
			"should forbid control character in imageReference.sharedGalleryImageID",
			func() field.ErrorList {
				return validateStorageImageRef(api.AzureImageReference{SharedGalleryImageID: ptr.To(control)}, fldPath.Child("imageReference"))
			},
			"providerSpec.imageReference.sharedGalleryImageID",
		},
		{
			"should forbid control character in urn publisher",
			func() field.ErrorList {
				return validateURN(control+":offer:sku:version", fldPath.Child("urn"))
			},
			"providerSpec.urn",
		},
		{
			"should forbid control character in capacityReservationGroupID",
			func() field.ErrorList {
				return validateCapacityReservationConfig(&api.CapacityReservation{CapacityReservationGroupID: ptr.To(control)}, fldPath.Child("capacityReservation"))
			},
			"providerSpec.capacityReservation.capacityReservationGroupID",
		},
		{
			"should forbid control character in tag key",
			func() field.ErrorList {
				return validateTags(map[string]string{
					control:                              "value",
					"kubernetes.io-cluster-shoot--ns--x": "1",
					"kubernetes.io-role-node":            "1",
				}, fldPath.Child("tags"))
			},
			"providerSpec.tags.key",
		},
		{
			"should forbid control character in tag value",
			func() field.ErrorList {
				return validateTags(map[string]string{
					"my-key":                             control,
					"kubernetes.io-cluster-shoot--ns--x": "1",
					"kubernetes.io-role-node":            "1",
				}, fldPath.Child("tags"))
			},
			"providerSpec.tags.value",
		},
	}

	for _, entry := range table {
		t.Run(entry.description, func(t *testing.T) {
			g := NewWithT(t)
			errList := entry.errList()
			g.Expect(errList).To(ContainElement(PointTo(MatchFields(IgnoreExtras, Fields{
				"Type":  Equal(field.ErrorTypeInvalid),
				"Field": Equal(entry.field),
			}))))
		})
	}
}

func createSecret(clientID, clientSecret, workloadIdentityTokenFile, subscriptionID, tenantID, userData string) *corev1.Secret {
	data := make(map[string][]byte, 4)
	if !utils.IsEmptyString(clientID) {
		data["clientID"] = encodeAndConvertToBytes(clientID)
	}
	if !utils.IsEmptyString(clientSecret) {
		data["clientSecret"] = encodeAndConvertToBytes(clientSecret)
	}
	if !utils.IsEmptyString(workloadIdentityTokenFile) {
		data["workloadIdentityTokenFile"] = encodeAndConvertToBytes(workloadIdentityTokenFile)
	}
	if !utils.IsEmptyString(subscriptionID) {
		data["subscriptionID"] = encodeAndConvertToBytes(subscriptionID)
	}
	if !utils.IsEmptyString(tenantID) {
		data["tenantID"] = encodeAndConvertToBytes(tenantID)
	}
	if !utils.IsEmptyString(userData) {
		data["userData"] = encodeAndConvertToBytes(userData)
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name: "test-secret",
		},
		Data: data,
		Type: "Opaque",
	}
}

func encodeAndConvertToBytes(value string) []byte {
	dst := make([]byte, base64.StdEncoding.EncodedLen(len(value)))
	base64.StdEncoding.Encode(dst, []byte(value))
	return dst
}
